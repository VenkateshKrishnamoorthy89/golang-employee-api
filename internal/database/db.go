package database

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"net"
	"time"

	"github.com/VenkateshKrishnamoorthy89/golang-employee-api/internal/config"
	"github.com/lib/pq"
)

// ConnectPostgres checks connectivity and transfers ownership of the pool to the caller.
func ConnectPostgres(ctx context.Context, cfg config.Postgres) (*sql.DB, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	db := sql.OpenDB(postgresConnector{cfg: postgresDriverConfig(cfg)})
	db.SetMaxOpenConns(cfg.MaxOpen)
	db.SetMaxIdleConns(cfg.MaxIdle)
	db.SetConnMaxLifetime(cfg.MaxLifetime)
	db.SetConnMaxIdleTime(cfg.MaxIdleTime)

	startup, cancel := context.WithTimeout(ctx, cfg.StartupTimeout)
	defer cancel()
	if err := db.PingContext(startup); err != nil {
		db.Close()
		return nil, dependencyError(startup, "PostgreSQL")
	}
	return db, nil
}

func postgresDriverConfig(cfg config.Postgres) pq.Config {
	// Typed fields avoid DSN interpolation and keep inherited PG* overrides
	// from changing the database selected by the application.
	return pq.Config{
		Host:               cfg.Host,
		Port:               uint16(cfg.Port),
		User:               cfg.User,
		Password:           cfg.Password,
		Database:           cfg.Name,
		SSLMode:            pq.SSLMode(cfg.TLSMode),
		SSLRootCert:        cfg.TLSRootCert,
		SSLSNI:             true,
		ConnectTimeout:     cfg.ConnectTimeout,
		MinProtocolVersion: "3.0",
		MaxProtocolVersion: "3.0",
		ClientEncoding:     "UTF8",
		Datestyle:          "ISO, MDY",
	}
}

type postgresConnector struct {
	cfg pq.Config
}

func (c postgresConnector) Driver() driver.Driver { return &pq.Driver{} }

func (c postgresConnector) Connect(ctx context.Context) (driver.Conn, error) {
	connector, err := pq.NewConnectorConfig(c.cfg)
	if err != nil {
		return nil, err
	}

	// pq observes context during dialing. Closing the socket also interrupts
	// its initial protocol handshake when the caller cancels.
	dialer := &startupDialer{ctx: ctx}
	connector.Dialer(dialer)
	conn, err := connector.Connect(ctx)
	dialer.clear()
	if err == nil && ctx.Err() != nil {
		conn.Close()
		return nil, ctx.Err()
	}
	return conn, err
}

type startupDialer struct {
	ctx  context.Context
	stop func() bool
}

func (d *startupDialer) clear() {
	if d.stop != nil {
		d.stop()
	}
}

func (d *startupDialer) Dial(network, addr string) (net.Conn, error) {
	return d.DialContext(d.ctx, network, addr)
}

func (d *startupDialer) DialTimeout(network, addr string, timeout time.Duration) (net.Conn, error) {
	ctx, cancel := context.WithTimeout(d.ctx, timeout)
	defer cancel()
	return d.DialContext(ctx, network, addr)
}

func (d *startupDialer) DialContext(ctx context.Context, network, addr string) (net.Conn, error) {
	d.clear()
	conn, err := (&net.Dialer{}).DialContext(ctx, network, addr)
	if err == nil {
		d.stop = context.AfterFunc(d.ctx, func() { conn.Close() })
	}
	return conn, err
}

func dependencyError(ctx context.Context, name string) error {
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("%s startup connectivity check: %w", name, err)
	}
	if deadline, ok := ctx.Deadline(); ok && !time.Now().Before(deadline) {
		return fmt.Errorf("%s startup connectivity check: %w", name, context.DeadlineExceeded)
	}
	return errors.New(name + " startup connectivity check failed")
}
