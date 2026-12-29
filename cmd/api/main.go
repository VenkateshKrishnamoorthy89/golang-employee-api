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

	"github.com/VenkateshKrishnamoorthy89/golang-employee-api/internal/config"
	"github.com/VenkateshKrishnamoorthy89/golang-employee-api/internal/database"
	"github.com/VenkateshKrishnamoorthy89/golang-employee-api/internal/repository"
	"github.com/VenkateshKrishnamoorthy89/golang-employee-api/internal/routes"
	"github.com/VenkateshKrishnamoorthy89/golang-employee-api/internal/service"
)

func main() {
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stderr, nil)))
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx); err != nil && !errors.Is(err, context.Canceled) {
		slog.Error("API stopped", "error", err)
		stop()
		os.Exit(1)
	}
}

func run(ctx context.Context) error {
	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("configuration: %w", err)
	}
	db, err := database.ConnectPostgres(ctx, cfg.Postgres)
	if err != nil {
		return fmt.Errorf("initialize PostgreSQL: %w", err)
	}
	defer db.Close()

	redisClient, err := database.ConnectRedis(ctx, cfg.Redis)
	if err != nil {
		return fmt.Errorf("initialize Redis: %w", err)
	}
	defer redisClient.Close()

	employees := service.NewEmployeeService(repository.NewEmployeeRepository(db), repository.NewEmployeeCache(redisClient))
	auth := service.NewAuthService(cfg.JWT, repository.NewUserRepository(db), repository.NewRefreshSessions(redisClient))
	handler := routes.New(employees, auth, func(ctx context.Context) bool {
		return db.PingContext(ctx) == nil && redisClient.Ping(ctx).Err() == nil
	})
	server := &http.Server{
		Addr:              cfg.HTTPAddress,
		Handler:           handler,
		ReadHeaderTimeout: 3 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      15 * time.Second,
		IdleTimeout:       time.Minute,
		MaxHeaderBytes:    32 << 10,
	}

	exit := make(chan error, 1)
	go func() {
		exit <- server.ListenAndServe()
	}()
	slog.Info("Employee API starting", "address", cfg.HTTPAddress)
	select {
	case err := <-exit:
		return err
	case <-ctx.Done():
		slog.Info("Employee API shutting down")
		shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := server.Shutdown(shutdown); err != nil {
			_ = server.Close()
			return fmt.Errorf("shutdown HTTP server: %w", err)
		}
		if err := <-exit; !errors.Is(err, http.ErrServerClosed) {
			return err
		}
		return nil
	}
}
