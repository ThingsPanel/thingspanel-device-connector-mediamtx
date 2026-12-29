package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"

	sdk "github.com/thingspanel/device-connector-sdk-go"
)

func flag(v bool) *bool { return &v }
func TestDiscoveryBothAPIGenerationsAndPagination(t *testing.T) {
	var calls atomic.Int32
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		u, p, ok := r.BasicAuth()
		if !ok || u != "monitor" || p != " secret " {
			t.Error("wrong Basic credential")
		}
		if r.Method != "GET" || r.URL.Path != "/control/v3/paths/list" {
			t.Error("unexpected write or route")
		}
		if r.URL.Query().Get("page") == "0" {
			fmt.Fprint(w, `{"items":[{"name":"zone/cam","ready":true,"readers":[{},{}]}],"pageCount":2,"itemCount":2}`)
		} else {
			fmt.Fprint(w, `{"items":[{"name":"empty","online":false,"readerCount":0}],"pageCount":2,"itemCount":2}`)
		}
	}))
	defer s.Close()
	cfg := map[string]any{"base_url": s.URL + "/control", "username": "monitor", "password": " secret ", "hls_base_url": "https://video.example.com/hls", "webrtc_base_url": "https://video.example.com/rtc"}
	h := newHandler(sdk.ConnectorInfo{})
	r, e := h.ListDevices(context.Background(), sdk.DeviceListRequest{Voucher: marshal(cfg), Page: 2, PageSize: 1})
	if e != nil {
		t.Fatal(e)
	}
	if calls.Load() != 2 || r.Total != 2 || len(r.List) != 1 || r.List[0].DeviceName != "zone/cam" {
		t.Fatalf("bad discovery: %+v", r)
	}
	if strings.Contains(r.List[0].AdditionalInfo, "secret") {
		t.Fatal("secret leaked")
	}
	var a map[string]any
	_ = json.Unmarshal([]byte(r.List[0].AdditionalInfo), &a)
	if a["reader_count"] != float64(2) || a["hls_playlist_url"] != "https://video.example.com/hls/zone/cam/index.m3u8" {
		t.Fatal(a)
	}
	r, e = h.ListDevices(context.Background(), sdk.DeviceListRequest{Voucher: marshal(cfg), Page: int(^uint(0) >> 1), PageSize: 100})
	if e != nil || len(r.List) != 0 {
		t.Fatal("large page overflow", e)
	}
}
func TestAuthenticationErrorsAndNoRedirect(t *testing.T) {
	for _, status := range []int{401, 403, 404, 500, 302} {
		t.Run(fmt.Sprint(status), func(t *testing.T) {
			var redirected atomic.Int32
			target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { redirected.Add(1) }))
			defer target.Close()
			s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("Authorization") != "Bearer token" {
					t.Error("missing bearer")
				}
				w.Header().Set("Location", target.URL)
				w.WriteHeader(status)
				fmt.Fprint(w, `password and private addresses must not escape`)
			}))
			defer s.Close()
			c, _ := newServiceClient(map[string]any{"base_url": s.URL, "api_key": "token"})
			_, e := c.paths(context.Background())
			if e == nil || strings.Contains(e.Error(), "password") || redirected.Load() != 0 {
				t.Fatal(e, redirected.Load())
			}
		})
	}
	for _, cfg := range []map[string]any{{"base_url": "ftp://x"}, {"base_url": "http://u:p@host"}, {"base_url": "http://host?secret=x"}, {"base_url": "http://host", "username": "u"}, {"base_url": "http://host", "api_key": "a", "username": "u", "password": "p"}, {"base_url": "http://host", "hls_base_url": "https://u:p@host"}} {
		if _, e := newServiceClient(cfg); e == nil {
			t.Fatal("accepted bad config")
		}
	}
	for _, body := range []string{`{}`, `{"items":[],"pageCount":101}`, `{"items":[{"name":"../x"}],"pageCount":1}`, `{"items":[{"name":"a"},{"name":"a"}],"pageCount":1}`, `{"items":[],"pageCount":-1}`, `not json`} {
		s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, body) }))
		c, _ := newServiceClient(map[string]any{"base_url": s.URL})
		if _, e := c.paths(context.Background()); e == nil {
			t.Error("accepted invalid schema", body)
		}
		s.Close()
	}
}
func TestStateTransitionsAndURLSafety(t *testing.T) {
	cfg := map[string]any{"remote_id": "zone/摄像头 1", "hls_base_url": "https://video.example.com/hls/", "webrtc_base_url": "https://video.example.com/rtc"}
	p := pathState{Name: value(cfg, "remote_id"), Ready: flag(true)}
	m := observation(cfg, []pathState{p}, nil)
	if m["ready"] != 1 || m["poll_state"] != "ready" {
		t.Fatal(m)
	}
	p.Ready = flag(false)
	m = observation(cfg, []pathState{p}, nil)
	if m["ready"] != 0 || m["poll_state"] != "not_ready" {
		t.Fatal(m)
	}
	p.Ready = flag(true)
	p.Online = flag(false)
	p.Available = flag(true)
	if p.ready() {
		t.Fatal("filler available mistaken for live source")
	}
	m = observation(cfg, nil, nil)
	if m["poll_state"] != "path_missing" {
		t.Fatal(m)
	}
	m = observation(cfg, nil, fmt.Errorf("network"))
	if m["api_reachable"] != 0 || m["ready"] != nil {
		t.Fatal("unreachable reported as measured stream state", m)
	}
	urls := playback(cfg, value(cfg, "remote_id"))
	if urls["whep_url"] != "https://video.example.com/rtc/zone/%E6%91%84%E5%83%8F%E5%A4%B4%201/whep" {
		t.Fatal(urls)
	}
	for _, p := range []string{"../x", "x/../a", "x//a", "a\\b", "a?password=x", "a#token", "x\n"} {
		if len(playback(cfg, p)) != 0 {
			t.Fatal("invalid playback path accepted")
		}
	}
	if deviceNumber("http://a", "Cam") == deviceNumber("http://b", "Cam") || deviceNumber("http://a", "Cam") == deviceNumber("http://a", "cam") {
		t.Fatal("path identity collision")
	}
}
func TestBindingReconciliationRestartUpdateDeleteAndFailure(t *testing.T) {
	cfg := map[string]any{"base_url": "http://upstream.example", "remote_id": "zone/cam"}
	body := `{"code":200,"data":[{"voucher":{"base_url":"http://upstream.example"},"devices":[{"id":"device1","protocol_config":{"remote_id":"zone/cam"},"voucher":{"username":"device-token"}}]}]}`
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer managed-token" || r.URL.Path != "/api/v1/plugin/service/access/list" {
			t.Error("invalid platform call")
		}
		fmt.Fprint(w, body)
	}))
	defer s.Close()
	info := sdk.ConnectorInfo{BackendURL: s.URL, RuntimeToken: "managed-token", ServiceIdentifier: "mediamtx"}
	p := sdk.NewPlatformClient(info, nil)
	h := newHandler(info)
	if e := reconcileOnce(context.Background(), p, h); e != nil {
		t.Fatal(e)
	}
	if h.snapshot()["device1"].token != "device-token" {
		t.Fatal("restart did not restore credential")
	}
	old := h.snapshot()["device1"]
	if e := h.OnConfigUpdate(context.Background(), sdk.ConfigUpdateRequest{DeviceID: "device1", DeviceConfig: cfg}); e != nil {
		t.Fatal(e)
	}
	body = strings.Replace(body, "device-token", "rotated-token", 1)
	if e := reconcileOnce(context.Background(), p, h); e != nil {
		t.Fatal(e)
	}
	if h.snapshot()["device1"] == old || h.snapshot()["device1"].token != "rotated-token" {
		t.Fatal("credential change ignored")
	}
	body = `{"data":[{"devices":[{"id":"invalid"}]}]}`
	if e := reconcileOnce(context.Background(), p, h); e == nil || len(h.snapshot()) != 1 {
		t.Fatal("bad platform response destroyed bindings")
	}
	body = `{"data":[]}`
	if e := reconcileOnce(context.Background(), p, h); e != nil || len(h.snapshot()) != 0 {
		t.Fatal("unbind failed", e)
	}
	body = `{"data":[{"devices":{}}]}`
	if e := reconcileOnce(context.Background(), p, h); e == nil {
		t.Fatal("invalid binding shape accepted")
	}
}
func TestSDKRoutes(t *testing.T) {
	h := newHandler(sdk.ConnectorInfo{})
	s := httptest.NewServer(sdk.NewServer(sdk.ConnectorInfo{ServiceIdentifier: "mediamtx", InstanceID: "unit"}, h))
	defer s.Close()
	for _, route := range []string{"/health", "/api/v1/form/config?form_type=SVCR", "/api/v1/form/config?form_type=VCRT", "/api/v1/form/config?form_type=CFG"} {
		r, e := http.Get(s.URL + route)
		if e != nil {
			t.Fatal(e)
		}
		r.Body.Close()
		if r.StatusCode != 200 {
			t.Fatal(route, r.StatusCode)
		}
	}
}
func TestRealControlAPI(t *testing.T) {
	base := os.Getenv("MEDIAMTX_TEST_API")
	if base == "" {
		t.Skip("isolated MediaMTX endpoint not supplied")
	}
	cfg := map[string]any{"base_url": base, "username": os.Getenv("MEDIAMTX_TEST_USERNAME"), "password": os.Getenv("MEDIAMTX_TEST_PASSWORD")}
	c, e := newServiceClient(cfg)
	if e != nil {
		t.Fatal(e)
	}
	paths, e := c.paths(context.Background())
	if e != nil {
		t.Fatal(e)
	}
	t.Logf("real upstream paths: %d", len(paths))
}
