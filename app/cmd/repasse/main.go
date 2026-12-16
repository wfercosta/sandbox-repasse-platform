package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/wfercosta/sandbox-repasse-platform/app/internal/local"
	"github.com/wfercosta/sandbox-repasse-platform/app/internal/messaging"
	"github.com/wfercosta/sandbox-repasse-platform/app/internal/postgres"
	"github.com/wfercosta/sandbox-repasse-platform/app/internal/service"
	"github.com/wfercosta/sandbox-repasse-platform/app/internal/telemetry"
	"github.com/wfercosta/sandbox-repasse-platform/app/migrations"
	"golang.org/x/sync/errgroup"
)

const healthAddress = "127.0.0.1:8080"

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, os.Args[1:]); err != nil {
		slog.Error("repasse", "error", err)
		os.Exit(1)
	}
}

func run(root context.Context, args []string) error {
	if len(args) != 1 {
		return errors.New("expected serve, live, ready, up or status")
	}
	mode := args[0]
	switch mode {
	case "live", "ready":
		return probe(root, mode)
	case "serve", "up", "status":
	default:
		return errors.New("invalid mode")
	}
	ctx, cancel := context.WithTimeout(root, 90*time.Second)
	defer cancel()
	if mode == "serve" || mode == "up" || mode == "status" {
		db, err := local.Database("MIGRATION_URL")
		if err != nil {
			return err
		}
		if err = local.Retry(ctx, func() error { return db.PingContext(ctx) }); err == nil {
			err = migrations.Run(ctx, db, mode != "status")
		}
		db.Close()
		if err != nil || mode != "serve" {
			return err
		}
	}
	db, err := local.Database("DATABASE_URL")
	if err != nil {
		return err
	}
	defer db.Close()
	check := func() error {
		_, err := db.ExecContext(ctx, "SELECT 1 FROM payout.saque LIMIT 0")
		return err
	}
	bus, err := messaging.New(os.Getenv("AWS_ENDPOINT_URL"))
	if err != nil {
		return err
	}
	if err = local.Retry(ctx, check); err != nil {
		return err
	}
	if err = local.Retry(ctx, func() error { return bus.Connect(ctx) }); err != nil {
		return fmt.Errorf("Floci: %w", err)
	}
	shutdown, err := telemetry.Init(ctx, "repasse")
	if err != nil {
		return err
	}
	defer telemetry.Flush(shutdown)
	slog.Info("ready")
	cancel()
	return serve(root, service.App{Store: postgres.Store{DB: db}, Bus: bus})
}

func probe(ctx context.Context, path string) error {
	client := http.Client{Timeout: 3 * time.Second}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+healthAddress+"/"+path, nil)
	if err != nil {
		return err
	}
	res, err := client.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusNoContent {
		return fmt.Errorf("health probe %s: %d", path, res.StatusCode)
	}
	return nil
}

func serve(root context.Context, app service.App) error {
	group, ctx := errgroup.WithContext(root)
	server := &http.Server{
		Addr: healthAddress, Handler: app.Health(),
		ReadHeaderTimeout: 2 * time.Second, WriteTimeout: 3 * time.Second,
	}
	group.Go(func() error {
		if err := server.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
			return err
		}
		return nil
	})
	group.Go(func() error {
		defer server.Close()
		<-ctx.Done()
		drain, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		return server.Shutdown(drain)
	})
	group.Go(func() error {
		app.Run(ctx)
		return nil
	})
	return group.Wait()
}
