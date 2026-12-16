package main

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/wfercosta/sandbox-repasse-platform/app/internal/fixture"
	"github.com/wfercosta/sandbox-repasse-platform/app/internal/local"
	"github.com/wfercosta/sandbox-repasse-platform/app/internal/messaging"
	"github.com/wfercosta/sandbox-repasse-platform/app/internal/telemetry"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, os.Args[1:]); err != nil {
		slog.Error("fixture", "error", err)
		os.Exit(1)
	}
}

func run(root context.Context, args []string) error {
	if !(len(args) == 1 && args[0] == "serve" || len(args) == 2 && args[0] == "demo") {
		return errors.New("expected serve or demo <success|failure|timeout>")
	}
	ctx, cancel := context.WithTimeout(root, 90*time.Second)
	defer cancel()

	bus, err := messaging.New(os.Getenv("AWS_ENDPOINT_URL"))
	if err != nil {
		return err
	}
	if err := local.Retry(ctx, func() error { return bus.Setup(ctx) }); err != nil {
		return err
	}
	db, err := local.Database("DATABASE_URL")
	if err != nil {
		return err
	}
	defer db.Close()
	if err := local.Retry(ctx, func() error {
		_, err := db.ExecContext(ctx, "SELECT 1 FROM fixture.psp_simulado LIMIT 0")
		return err
	}); err != nil {
		return err
	}
	shutdown, err := telemetry.Init(ctx, "repasse-fixture")
	if err != nil {
		return err
	}
	defer telemetry.Flush(shutdown)

	simulator := fixture.Simulator{DB: db, Bus: bus}
	if args[0] == "demo" {
		return simulator.Demo(ctx, args[1])
	}
	simulator.Run(root)
	return nil
}
