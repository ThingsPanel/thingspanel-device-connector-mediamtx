package main

import (
	"context"
	sdk "github.com/thingspanel/device-connector-sdk-go"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
)

func main() {
	info := sdk.FromEnv()
	if info.ServiceIdentifier == "" || info.InstanceID == "" {
		slog.Error("CONNECTOR_SERVICE_IDENTIFIER and CONNECTOR_INSTANCE_ID are required")
		os.Exit(1)
	}
	h := newHandler(info)
	s := sdk.NewServer(info, h)
	ctx, cancel := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer cancel()
	go h.runTelemetry(ctx)
	go startReconciliation(ctx, s.Platform(), h)
	if e := s.Run(ctx); e != nil {
		slog.Error("connector stopped")
		os.Exit(1)
	}
}
