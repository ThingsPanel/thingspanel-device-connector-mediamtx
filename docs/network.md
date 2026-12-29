# 网络和反向代理

依据：[Control API](https://mediamtx.org/docs/references/control-api)、[子路径代理](https://mediamtx.org/docs/features/expose-the-server-in-a-subfolder)、[WebRTC 网络](https://mediamtx.org/docs/features/webrtc-specific-features)。

| 连接 | 默认端口 | 可达方 |
| --- | --- | --- |
| API HTTP，需 api: yes | TCP 9997 | 插件 |
| HLS HTTP | TCP 8888 | 浏览器 |
| WebRTC HTTP/WHEP | TCP 8889 | 浏览器 |
| WebRTC ICE | UDP 8189，可配置 TCP/TURN | 浏览器 |
| RTSP 发布/读 | TCP 8554 | 现有媒体源，本插件不连接 |

实际端口按服务配置。插件显式接收播放地址，不从管理地址猜测。子路径代理片段（需部署方配置 TLS、认证、CORS 和服务地址）：

```nginx
location /hls/ {
  proxy_pass http://mediamtx:8888/;
  proxy_set_header Host $host;
  proxy_set_header X-Forwarded-Proto $scheme;
}
location /rtc/ {
  proxy_pass http://mediamtx:8889/;
  proxy_redirect / /rtc/;
  proxy_set_header Host $host;
  proxy_set_header X-Forwarded-Proto $scheme;
}
```

proxy_pass 结尾斜线剥除前缀。WHEP Location 和 DELETE 会话请求必须经过同一代理；跨域时需允许实际来源、方法及请求头，暴露 Location，协调服务的 hlsAllowOrigins/webrtcAllowOrigins。

HTTP 代理只处理 WebRTC 信令。媒体还需 webrtcAdditionalHosts 通告浏览器可达地址及正确 ICE 端口，或 TCP/TURN。容器随机映射 UDP 端口而不修正 SDP 通告会导致页面能打开却无画面。HTTPS 平台页面要使用 HTTPS 视频入口。
