package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"os/signal"

	"github.com/VenkateshKrishnamoorthy89/golang-employee-api/internal/config"
	"github.com/VenkateshKrishnamoorthy89/golang-employee-api/internal/database"
	"github.com/VenkateshKrishnamoorthy89/golang-employee-api/internal/models"
	"github.com/VenkateshKrishnamoorthy89/golang-employee-api/internal/repository"
	"github.com/VenkateshKrishnamoorthy89/golang-employee-api/internal/service"
)

func main() {
	if len(os.Args) != 2 {
		log.Fatal("usage: provision-admin USERNAME (pipe the password on standard input)")
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	err := run(ctx, os.Args[1])
	stop()
	if err != nil {
		log.Fatal(err)
	}
}

func run(ctx context.Context, username string) error {
	info, err := os.Stdin.Stat()
	if err != nil || info.Mode()&os.ModeCharDevice != 0 {
		return errors.New("pipe the password from a masked prompt or a secret provider")
	}
	password, err := io.ReadAll(io.LimitReader(os.Stdin, 75))
	if err != nil || len(password) == 75 {
		return errors.New("could not read password of at most 72 bytes")
	}
	if bytes.HasSuffix(password, []byte("\n")) {
		password = bytes.TrimSuffix(password, []byte("\n"))
		password = bytes.TrimSuffix(password, []byte("\r"))
	}
	admin, err := service.NewAccount(models.Credentials{Username: username, Password: string(password)}, models.RoleAdmin)
	clear(password)
	if err != nil {
		return err
	}
	cfg, err := config.LoadPostgres()
	if err != nil {
		return fmt.Errorf("configuration: %w", err)
	}
	db, err := database.ConnectPostgres(ctx, cfg)
	if err != nil {
		return fmt.Errorf("initialize PostgreSQL: %w", err)
	}
	defer db.Close()
	if _, err := repository.NewUserRepository(db).Create(ctx, admin); err != nil {
		if errors.Is(err, models.ErrConflict) {
			return errors.New("username already registered")
		}
		return errors.New("could not provision administrator")
	}
	log.Print("Administrator created")
	return nil
}
