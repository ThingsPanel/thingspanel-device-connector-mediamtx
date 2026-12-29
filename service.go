package main

import (
	"context"
	"encoding/json"
	"errors"
	mqtt "github.com/eclipse/paho.mqtt.golang"
	sdk "github.com/thingspanel/device-connector-sdk-go"
	"sort"
	"strings"
	"sync"
	"time"
)

type binding struct {
	config map[string]any
	token  string
	client mqtt.Client
}
type handler struct {
	info      sdk.ConnectorInfo
	mu        sync.Mutex
	bindings  map[string]*binding
	reconcile chan struct{}
}

func newHandler(i sdk.ConnectorInfo) *handler {
	return &handler{info: i, bindings: map[string]*binding{}, reconcile: make(chan struct{}, 1)}
}
func (h *handler) FormConfig(context.Context) (sdk.FormConfig, error) {
	props := map[string]any{}
	for k, title := range map[string]string{"base_url": "Control API 地址（如 http://mediamtx:9997）", "username": "API Basic 用户名（可选）", "password": "API Basic 密码", "api_key": "API Bearer Token（与 Basic 二选一）", "hls_base_url": "浏览器 HLS 地址（可选，如 https://video.example.com/hls）", "webrtc_base_url": "浏览器 WebRTC 地址（可选，如 https://video.example.com/rtc）"} {
		p := map[string]any{"type": "string", "title": title}
		if k == "password" || k == "api_key" {
			p["inputType"] = "password"
		}
		props[k] = p
	}
	return sdk.FormConfig{Schema: map[string]any{"type": "object", "title": "MediaMTX 服务接入", "properties": props, "required": []string{"base_url"}, "x-order": []string{"base_url", "username", "password", "api_key", "hls_base_url", "webrtc_base_url"}}}, nil
}
func (h *handler) FormConfigFor(ctx context.Context, r sdk.FormConfigRequest) (sdk.FormConfig, error) {
	if r.FormType == "CFG" {
		return sdk.FormConfig{Schema: map[string]any{"type": "object", "title": "MediaMTX 路径（通过发现绑定）", "properties": map[string]any{}}}, nil
	}
	return h.FormConfig(ctx)
}
func (h *handler) RawFormDataFor(_ context.Context, r sdk.FormConfigRequest) (any, bool, error) {
	if r.FormType == "VCRT" {
		return map[string]any{}, true, nil
	}
	return nil, false, nil
}
func (h *handler) ListDevices(ctx context.Context, r sdk.DeviceListRequest) (sdk.DeviceListResponse, error) {
	cfg := map[string]any{}
	if json.Unmarshal([]byte(r.Voucher), &cfg) != nil {
		return sdk.DeviceListResponse{}, errors.New("invalid access point JSON")
	}
	c, e := newServiceClient(cfg)
	if e != nil {
		return sdk.DeviceListResponse{}, e
	}
	items, e := c.paths(ctx)
	if e != nil {
		return sdk.DeviceListResponse{}, e
	}
	list := make([]sdk.DiscoveredDevice, 0, len(items))
	for _, p := range items {
		extra := playback(cfg, p.Name)
		extra["ready"] = p.ready()
		extra["reader_count"] = p.readers()
		list = append(list, sdk.DiscoveredDevice{DeviceName: p.Name, DeviceNumber: deviceNumber(c.base, p.Name), Description: "MediaMTX 视频路径", ProtocolConfig: marshal(map[string]any{"remote_id": p.Name}), AdditionalInfo: marshal(extra)})
	}
	sort.Slice(list, func(i, j int) bool { return list[i].DeviceName < list[j].DeviceName })
	page, size := r.Page, r.PageSize
	if page < 1 {
		page = 1
	}
	if size < 1 {
		size = 10
	}
	if size > 100 {
		size = 100
	}
	start := len(list)
	if page-1 <= len(list)/size {
		start = (page - 1) * size
	}
	end := start + size
	if end > len(list) {
		end = len(list)
	}
	return sdk.DeviceListResponse{Total: len(list), List: list[start:end]}, nil
}
func (h *handler) OnDeviceAdd(_ context.Context, r sdk.DeviceAddRequest) error {
	if r.DeviceID == "" || !validPath(value(r.DeviceConfig, "remote_id")) {
		return errors.New("device ID and valid discovered remote_id required")
	}
	if _, e := newServiceClient(r.DeviceConfig); e != nil {
		return e
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	old := h.bindings[r.DeviceID]
	var c mqtt.Client
	if old != nil {
		if old.token == r.AccessToken && sameConfig(old.config, r.DeviceConfig) {
			return nil
		}
		if old.client != nil {
			old.client.Disconnect(50)
		}
	}
	h.bindings[r.DeviceID] = &binding{config: clone(r.DeviceConfig), token: r.AccessToken, client: c}
	return nil
}
func (h *handler) OnConfigUpdate(ctx context.Context, r sdk.ConfigUpdateRequest) error {
	h.mu.Lock()
	old := h.bindings[r.DeviceID]
	token := ""
	if old != nil {
		token = old.token
	}
	h.mu.Unlock()
	return h.OnDeviceAdd(ctx, sdk.DeviceAddRequest{DeviceID: r.DeviceID, DeviceConfig: r.DeviceConfig, AccessToken: token})
}
func (h *handler) OnDeviceDelete(_ context.Context, r sdk.DeviceDeleteRequest) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if b := h.bindings[r.DeviceID]; b != nil && b.client != nil {
		b.client.Disconnect(50)
	}
	delete(h.bindings, r.DeviceID)
	return nil
}
func (h *handler) OnEvent(context.Context, sdk.EventNotification) error {
	select {
	case h.reconcile <- struct{}{}:
	default:
	}
	return nil
}
func value(m map[string]any, k string) string  { return strings.TrimSpace(secret(m, k)) }
func secret(m map[string]any, k string) string { s, _ := m[k].(string); return s }
func marshal(v any) string                     { b, _ := json.Marshal(v); return string(b) }
func clone(m map[string]any) map[string]any {
	o := map[string]any{}
	for k, v := range m {
		o[k] = v
	}
	return o
}
func sameConfig(a, b map[string]any) bool { return marshal(a) == marshal(b) }
func (h *handler) snapshot() map[string]*binding {
	h.mu.Lock()
	defer h.mu.Unlock()
	o := map[string]*binding{}
	for k, b := range h.bindings {
		o[k] = b
	}
	return o
}
func (h *handler) runTelemetry(ctx context.Context) {
	t := time.NewTicker(10 * time.Second)
	defer t.Stop()
	defer func() {
		for id := range h.snapshot() {
			_ = h.OnDeviceDelete(context.Background(), sdk.DeviceDeleteRequest{DeviceID: id})
		}
	}()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			h.publishTelemetry(ctx)
		}
	}
}
func (h *handler) publishTelemetry(ctx context.Context) {
	if h.info.MQTTBroker == "" {
		return
	}
	type result struct {
		paths []pathState
		err   error
	}
	cache := map[string]result{}
	for id, b := range h.snapshot() {
		key := marshal(map[string]any{"base_url": b.config["base_url"], "username": b.config["username"], "password": b.config["password"], "api_key": b.config["api_key"]})
		r, ok := cache[key]
		if !ok {
			c, e := newServiceClient(b.config)
			r.err = e
			if e == nil {
				r.paths, r.err = c.paths(ctx)
			}
			cache[key] = r
		}
		payload := observation(b.config, r.paths, r.err)
		h.mu.Lock()
		if h.bindings[id] != b || b.token == "" {
			h.mu.Unlock()
			continue
		}
		if b.client == nil || !b.client.IsConnected() {
			if b.client != nil {
				b.client.Disconnect(50)
			}
			opts := mqtt.NewClientOptions().AddBroker(h.info.MQTTBroker).SetClientID("mediamtx-" + id).SetUsername(b.token).SetConnectTimeout(3 * time.Second).SetAutoReconnect(false).SetWriteTimeout(3 * time.Second)
			b.client = mqtt.NewClient(opts)
			token := b.client.Connect()
			if !token.WaitTimeout(4*time.Second) || token.Error() != nil {
				b.client.Disconnect(0)
				b.client = nil
				h.mu.Unlock()
				continue
			}
		}
		t := b.client.Publish("devices/telemetry", 1, false, marshal(payload))
		if t.WaitTimeout(4*time.Second) && t.Error() == nil {
			state := "0"
			if payload["ready"] == 1 {
				state = "1"
			}
			st := b.client.Publish("devices/status/"+id, 1, false, state)
			st.WaitTimeout(4 * time.Second)
		}
		h.mu.Unlock()
	}
}
