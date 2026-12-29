package main

import (
	"context"
	"encoding/json"
	"fmt"
	mqtt "github.com/eclipse/paho.mqtt.golang"
	sdk "github.com/thingspanel/device-connector-sdk-go"
	"net/http"
	"net/http/httptest"
	"os"
	"sync/atomic"
	"testing"
	"time"
)

func TestActualMQTTBindingLifecycle(t *testing.T) {
	broker := os.Getenv("MEDIAMTX_TEST_MQTT")
	if broker == "" {
		t.Skip("isolated MQTT broker not supplied")
	}
	type received struct {
		topic string
		body  string
	}
	events := make(chan received, 50)
	sub := mqtt.NewClient(mqtt.NewClientOptions().AddBroker(broker).SetClientID("mtx-acceptance-subscriber").SetDefaultPublishHandler(func(_ mqtt.Client, m mqtt.Message) { events <- received{m.Topic(), string(m.Payload())} }))
	wait := func(tok mqtt.Token) {
		t.Helper()
		if !tok.WaitTimeout(5*time.Second) || tok.Error() != nil {
			t.Fatal("MQTT operation failed", tok.Error())
		}
	}
	wait(sub.Connect())
	defer sub.Disconnect(100)
	wait(sub.Subscribe("devices/#", 1, nil))
	var calls atomic.Int32
	var fail atomic.Bool
	var block atomic.Bool
	entered := make(chan struct{}, 1)
	release := make(chan struct{})
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if block.Load() {
			entered <- struct{}{}
			<-release
		}
		if fail.Load() {
			w.WriteHeader(503)
			return
		}
		fmt.Fprint(w, `{"items":[{"name":"cam","online":true,"readerCount":3}],"pageCount":1}`)
	}))
	defer upstream.Close()
	h := newHandler(sdk.ConnectorInfo{MQTTBroker: broker})
	cfg := map[string]any{"base_url": upstream.URL, "remote_id": "cam"}
	for _, id := range []string{"first", "second"} {
		if e := h.OnDeviceAdd(context.Background(), sdk.DeviceAddRequest{DeviceID: id, DeviceConfig: cfg, AccessToken: id + "-credential"}); e != nil {
			t.Fatal(e)
		}
	}
	check := func(count int, wantReachable float64, wantStatus string) {
		t.Helper()
		telemetry, status := 0, 0
		deadline := time.After(5 * time.Second)
		for telemetry < count || status < count {
			select {
			case e := <-events:
				if e.topic == "devices/telemetry" {
					var p map[string]any
					if json.Unmarshal([]byte(e.body), &p) != nil || p["api_reachable"] != wantReachable {
						t.Fatal(e)
					}
					if wantReachable == 1 && (p["ready"] != float64(1) || p["reader_count"] != float64(3)) {
						t.Fatal(p)
					}
					if wantReachable == 0 && p["ready"] != nil {
						t.Fatal("fabricated source state", p)
					}
					telemetry++
				} else {
					if e.body != wantStatus {
						t.Fatal(e)
					}
					status++
				}
			case <-deadline:
				t.Fatal("missing MQTT telemetry or status", telemetry, status)
			}
		}
	}
	h.publishTelemetry(context.Background())
	check(2, 1, "1")
	if calls.Load() != 1 {
		t.Fatal("same upstream not grouped")
	}
	fail.Store(true)
	h.publishTelemetry(context.Background())
	check(2, 0, "0")
	fail.Store(false)
	_ = h.OnDeviceDelete(context.Background(), sdk.DeviceDeleteRequest{DeviceID: "first"})
	h.publishTelemetry(context.Background())
	check(1, 1, "1")
	if len(h.snapshot()) != 1 {
		t.Fatal("unbind retained client")
	}
	// A binding deleted while its upstream request is in flight cannot create a late MQTT session.
	block.Store(true)
	done := make(chan struct{})
	go func() { h.publishTelemetry(context.Background()); close(done) }()
	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		t.Fatal("request did not enter")
	}
	_ = h.OnDeviceDelete(context.Background(), sdk.DeviceDeleteRequest{DeviceID: "second"})
	close(release)
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("poll did not finish")
	}
	select {
	case e := <-events:
		t.Fatal("late publish after unbind", e)
	case <-time.After(200 * time.Millisecond):
	}
	if len(h.snapshot()) != 0 {
		t.Fatal("binding not removed")
	}
}
