#!/usr/bin/env python3
"""Isolated synthetic-video acceptance. Requires official MediaMTX, ffmpeg and Playwright.
MEDIAMTX_BINARY=/path/to/mediamtx python3 scripts/live_media.py /path/to/evidence
All listeners are loopback; no existing containers or platform data are changed.
"""
import http.server,json,os,pathlib,secrets,subprocess,sys,tempfile,threading,time,urllib.request,urllib.error,base64
from playwright.sync_api import sync_playwright
OUT=pathlib.Path(sys.argv[1]); OUT.mkdir(parents=True,exist_ok=True)
BASE=59400
API=f'http://127.0.0.1:{BASE+97}'; RTSP=f'rtsp://127.0.0.1:{BASE+54}/synthetic'
secret=secrets.token_hex(16)
auth='Basic '+base64.b64encode(('monitor:'+secret).encode()).decode()
def api():
 with urllib.request.urlopen(urllib.request.Request(API+'/v3/paths/list',headers={'Authorization':auth}),timeout=5) as r:return json.load(r)
def state():return next(p for p in api()['items'] if p['name']=='synthetic')
def wait_for(pred,seconds=20):
 deadline=time.monotonic()+seconds
 while time.monotonic()<deadline:
  try:
   v=pred()
   if v:return v
  except (OSError,StopIteration):pass
  time.sleep(.25)
 raise AssertionError('condition not met before deadline')
class Proxy(http.server.BaseHTTPRequestHandler):
 def log_message(self,*args):pass
 def do_GET(self):self.proxy()
 def do_HEAD(self):self.proxy()
 def do_POST(self):self.proxy()
 def do_PATCH(self):self.proxy()
 def do_DELETE(self):self.proxy()
 def do_OPTIONS(self):self.proxy()
 def proxy(self):
  prefix='/rtc/' if self.path.startswith('/rtc/') else '/hls/'
  port=BASE+89 if prefix=='/rtc/' else BASE+88
  body=self.rfile.read(int(self.headers.get('Content-Length',0))) or None
  headers={k:v for k,v in self.headers.items() if k.lower() not in ('host','connection','content-length')}
  req=urllib.request.Request(f'http://127.0.0.1:{port}/'+self.path[len(prefix):],data=body,headers=headers,method=self.command)
  try:resp=urllib.request.urlopen(req,timeout=15)
  except urllib.error.HTTPError as e:resp=e
  data=resp.read();self.send_response(resp.status)
  for k,v in resp.headers.items():
   if k.lower() in ('content-length','transfer-encoding','connection','server','date'):continue
   if k.lower()=='location':
    from urllib.parse import urlsplit
    u=urlsplit(v);v=prefix.rstrip('/')+(u.path if u.path.startswith('/') else '/'+u.path)
   self.send_header(k,v)
  self.send_header('Content-Length',str(len(data)));self.end_headers()
  if self.command!='HEAD':self.wfile.write(data)
  resp.close()
def publisher(log):
 return subprocess.Popen(['ffmpeg','-hide_banner','-loglevel','error','-re','-f','lavfi','-i','testsrc2=size=320x180:rate=10','-an','-c:v','libx264','-threads','1','-preset','ultrafast','-tune','zerolatency','-profile:v','baseline','-g','10','-pix_fmt','yuv420p','-f','rtsp','-rtsp_transport','tcp',RTSP],stdout=log,stderr=log)
def stop(p):
 if p and p.poll() is None:
  p.terminate()
  try:p.wait(timeout=5)
  except subprocess.TimeoutExpired:p.kill();p.wait()
results={'upstream_version':'1.23.0','media':'synthetic testsrc2 320x180 10fps H264 baseline, silent','platform_install':'not_run','checks':{}}
server=pub=proxy=None
with tempfile.TemporaryDirectory(prefix='tp-mediamtx-live-') as tmp:
 tmp=pathlib.Path(tmp)
 cfg=f'''logLevel: warn
api: yes
apiAddress: 127.0.0.1:{BASE+97}
rtsp: yes
rtspAddress: 127.0.0.1:{BASE+54}
rtspTransports: [tcp]
rtmp: no
srt: no
moq: no
playback: no
hls: yes
hlsAddress: 127.0.0.1:{BASE+88}
hlsVariant: mpegts
hlsSegmentDuration: 1s
hlsSegmentCount: 3
webrtc: yes
webrtcAddress: 127.0.0.1:{BASE+89}
webrtcLocalUDPAddress: 127.0.0.1:{BASE+19}
webrtcIPsFromInterfaces: no
webrtcAdditionalHosts: [127.0.0.1]
authInternalUsers:
  - user: monitor
    pass: {secret}
    ips: []
    permissions: [{{action: api}}]
  - user: any
    pass: ""
    ips: []
    permissions: [{{action: publish}}, {{action: read}}]
pathDefaults:
  record: no
paths:
  synthetic:
    source: publisher
  dormant:
    source: publisher
'''
 (tmp/'config.yml').write_text(cfg);(tmp/'config.yml').chmod(0o600)
 with (OUT/'upstream.log').open('w') as log,(OUT/'synthetic-publisher.log').open('w') as plog:
  try:
   server=subprocess.Popen([os.environ['MEDIAMTX_BINARY'],str(tmp/'config.yml')],cwd=tmp,stdout=log,stderr=log)
   wait_for(api);results['checks']['control_api_v3']=True
   pub=publisher(plog);wait_for(lambda:state()['online']);results['checks']['source_ready']=True
   # Also exercise the connector's exact client against this authenticated service.
   env={**os.environ,'MEDIAMTX_TEST_API':API,'MEDIAMTX_TEST_USERNAME':'monitor','MEDIAMTX_TEST_PASSWORD':secret}
   run=subprocess.run(['go','test','-run','TestRealControlAPI','-v','.'],env=env,capture_output=True,text=True,check=True)
   (OUT/'connector-real-api.log').write_text(run.stdout)
   proxy=http.server.ThreadingHTTPServer(('127.0.0.1',BASE+80),Proxy);threading.Thread(target=proxy.serve_forever,daemon=True).start()
   hls=f'http://127.0.0.1:{BASE+80}/hls/synthetic/index.m3u8'
   decoded=subprocess.run(['ffmpeg','-hide_banner','-loglevel','error','-threads','1','-i',hls,'-frames:v','10','-an','-f','null','-','-progress','pipe:1'],capture_output=True,text=True,timeout=35,check=True)
   (OUT/'hls-decode.log').write_text(decoded.stdout+decoded.stderr)
   assert 'frame=10' in decoded.stdout
   results['checks']['hls_reverse_proxy_decoded_frames']=10
   with sync_playwright() as pw:
    browser=pw.chromium.launch(channel='chrome',headless=True,args=['--autoplay-policy=no-user-gesture-required'])
    page=browser.new_page();errors=[];page.on('pageerror',lambda e:errors.append(str(e)))
    page.goto(f'http://127.0.0.1:{BASE+80}/rtc/synthetic/',wait_until='load')
    page.wait_for_function("document.querySelector('video').videoWidth===320 && document.querySelector('video').currentTime>1",timeout=30000)
    metrics=page.locator('video').evaluate('(v)=>({width:v.videoWidth,height:v.videoHeight,currentTime:v.currentTime,decodedFrames:v.getVideoPlaybackQuality().totalVideoFrames})')
    assert metrics['decodedFrames']>0
    results['checks']['webrtc_reverse_proxy_browser']=metrics
    wait_for(lambda:state()['readerCount']>=1);results['checks']['active_readers_observed']=state()['readerCount']
    page.screenshot(path=str(OUT/'webrtc-synthetic.png'))
    stop(pub);wait_for(lambda:not state()['online']);results['checks']['source_disconnect_detected']=True
    pub=publisher(plog);wait_for(lambda:state()['online']);results['checks']['source_reconnect_detected']=True
    # MediaMTX's own player reconnects the WHEP session after interruption.
    page.wait_for_function("document.querySelector('video').readyState>=2 && document.querySelector('video').videoWidth===320",timeout=30000)
    before=page.locator('video').evaluate('(v)=>v.currentTime')
    page.wait_for_function('(t)=>document.querySelector("video").currentTime>t+0.5',arg=before,timeout=30000)
    results['checks']['webrtc_playback_resumed']=True
    browser.close()
   stop(pub);pub=None
   results['passed']=True
  except Exception as e:
   results['passed']=False;results['error']=str(e).replace(secret,'[redacted]')[:500]
  finally:
   stop(pub)
   if proxy:proxy.shutdown()
   stop(server)
   (OUT/'live-media.json').write_text(json.dumps(results,ensure_ascii=False,indent=2)+'\n')
print(json.dumps(results,ensure_ascii=False,indent=2))
sys.exit(0 if results.get('passed') else 1)
