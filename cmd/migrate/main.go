package main

import (
	"context"
	"fmt"
	"log"
	"os"
	"os/signal"
	"time"

	"github.com/VenkateshKrishnamoorthy89/golang-employee-api/internal/config"
	"github.com/VenkateshKrishnamoorthy89/golang-employee-api/internal/database"
	"github.com/VenkateshKrishnamoorthy89/golang-employee-api/internal/migrations"
)

func main() {
	if len(os.Args) != 2 || os.Args[1] != "up" {
		log.Fatal("usage: migrate up")
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	if err := run(ctx); err != nil {
		log.Print(err)
		stop()
		os.Exit(1)
	}
}

func run(ctx context.Context) error {
	cfg, err := config.LoadPostgres()
	if err != nil {
		return fmt.Errorf("configuration: %w", err)
	}
	db, err := database.ConnectPostgres(ctx, cfg)
	if err != nil {
		return fmt.Errorf("initialize PostgreSQL: %w", err)
	}
	defer db.Close()

	migrationCtx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	applied, err := migrations.Apply(migrationCtx, db)
	if err != nil {
		return err
	}
	log.Printf("Applied %d migration(s)", applied)
	return nil
}
