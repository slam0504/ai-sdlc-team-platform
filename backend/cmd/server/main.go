package main

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/slam0504/go-ddd-adapters/logger/slogger"
	httpstdlib "github.com/slam0504/go-ddd-adapters/transport/http/stdlib"
	"github.com/slam0504/go-ddd-core/bootstrap"
)

func run(ctx context.Context) error {
	cfg, err := LoadServerConfigFromEnv(os.Getenv)
	if err != nil {
		return err
	}
	log := slogger.New(slogger.Config{Level: slog.LevelInfo, Format: "json"})

	var pool *pgxpool.Pool
	var rootHandler http.Handler

	app := bootstrap.New(bootstrap.Options{
		Logger:          log,
		ShutdownTimeout: 15 * time.Second,
	})

	app.Use(bootstrap.ModuleFunc{
		ModuleName: "postgres-and-routes",
		StartFn: func(startCtx context.Context, _ *bootstrap.App) error {
			p, err := pgxpool.New(startCtx, cfg.DatabaseURL)
			if err != nil {
				return fmt.Errorf("connect postgres: %w", err)
			}
			if err := p.Ping(startCtx); err != nil {
				p.Close()
				return fmt.Errorf("ping postgres: %w", err)
			}
			h, err := BuildServerHandler(startCtx, p, cfg)
			if err != nil {
				p.Close()
				return err
			}
			pool = p
			rootHandler = h
			return nil
		},
		StopFn: func(context.Context) error {
			if pool != nil {
				pool.Close()
			}
			return nil
		},
	})

	app.Use(bootstrap.ModuleFunc{
		ModuleName: "http-server",
		StartFn: func(startCtx context.Context, a *bootstrap.App) error {
			srv := httpstdlib.New(cfg.HTTPAddr, rootHandler, httpstdlib.WithLogger(log))
			a.Set("http.server", srv)
			return srv.Module().Start(startCtx, a)
		},
		StopFn: func(stopCtx context.Context) error {
			if v, ok := app.Get("http.server"); ok {
				if srv, ok := v.(interface{ Module() bootstrap.ModuleFunc }); ok {
					return srv.Module().Stop(stopCtx)
				}
			}
			return nil
		},
	})

	return app.Run(ctx)
}

func main() {
	if err := run(context.Background()); err != nil {
		fmt.Fprintf(os.Stderr, "server exited with error: %v\n", err)
		os.Exit(1)
	}
}
