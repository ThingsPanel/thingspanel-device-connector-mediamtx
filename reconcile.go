package main

import (
	"context"
	"encoding/json"
	"errors"
	sdk "github.com/thingspanel/device-connector-sdk-go"
	"log/slog"
	"os"
	"time"
)

func startReconciliation(ctx context.Context, p *sdk.PlatformClient, h *handler) {
	if h.info.BackendURL == "" {
		slog.Warn("platform reconciliation disabled: no backend configured")
		return
	}
	interval := 60 * time.Second
	if d, e := time.ParseDuration(os.Getenv("SERVICE_SYNC_INTERVAL")); e == nil && d >= 5*time.Second {
		interval = d
	}
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		if e := reconcileOnce(ctx, p, h); e != nil {
			if sdk.IsAuthFailure(e) {
				slog.Error("platform rejected managed identity")
				return
			}
			slog.Warn("binding reconciliation failed; retaining last successful bindings")
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		case <-h.reconcile:
		}
	}
}
func parseMap(v any) map[string]any {
	var out map[string]any
	switch x := v.(type) {
	case string:
		_ = json.Unmarshal([]byte(x), &out)
	case map[string]any:
		out = clone(x)
	}
	if out == nil {
		return map[string]any{}
	}
	return out
}
func reconcileOnce(ctx context.Context, p *sdk.PlatformClient, h *handler) error {
	raw, e := p.ServiceAccessList(ctx)
	if e != nil {
		return e
	}
	var accesses []map[string]any
	if json.Unmarshal(raw, &accesses) != nil {
		return errors.New("invalid platform binding list")
	}
	desired := map[string]*binding{}
	for _, a := range accesses {
		voucher := parseMap(a["voucher"])
		items, ok := a["devices"].([]any)
		if !ok && a["devices"] != nil {
			return errors.New("invalid platform device list")
		}
		for _, v := range items {
			d, ok := v.(map[string]any)
			if !ok {
				return errors.New("invalid platform device")
			}
			id := value(d, "id")
			if id == "" {
				return errors.New("missing platform device ID")
			}
			if desired[id] != nil {
				return errors.New("duplicate platform device ID")
			}
			cfg := clone(voucher)
			for k, v := range parseMap(d["protocol_config"]) {
				cfg[k] = v
			}
			if !validPath(value(cfg, "remote_id")) {
				return errors.New("invalid path binding")
			}
			if _, e := newServiceClient(cfg); e != nil {
				return e
			}
			desired[id] = &binding{config: cfg, token: value(parseMap(d["voucher"]), "username")}
		}
	}
	for id, b := range desired {
		if e = h.OnDeviceAdd(ctx, sdk.DeviceAddRequest{DeviceID: id, DeviceConfig: b.config, AccessToken: b.token}); e != nil {
			return e
		}
	}
	for id := range h.snapshot() {
		if desired[id] == nil {
			_ = h.OnDeviceDelete(ctx, sdk.DeviceDeleteRequest{DeviceID: id})
		}
	}
	return nil
}
