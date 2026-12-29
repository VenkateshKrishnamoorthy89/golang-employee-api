package database

import (
	"context"
	"errors"
	"io"
	"net"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/VenkateshKrishnamoorthy89/golang-employee-api/internal/config"
)

func TestPostgresConnectionSettingsArePassedUnchanged(t *testing.T) {
	cfg := postgresSettings("[::1]:5432")
	cfg.User = "app user@local"
	cfg.Password = "synthetic-:/?#[]@%&+"
	cfg.Name = "app / test?&"
	cfg.TLSMode = "verify-full"

	cfg.TLSRootCert = "test path/ca.crt"
	decoded := postgresDriverConfig(cfg)
	if decoded.Host != cfg.Host || int(decoded.Port) != cfg.Port ||
		decoded.User != cfg.User || decoded.Password != cfg.Password || decoded.Database != cfg.Name ||
		string(decoded.SSLMode) != cfg.TLSMode || decoded.SSLRootCert != cfg.TLSRootCert ||
		decoded.ConnectTimeout != cfg.ConnectTimeout {
		t.Fatal("PostgreSQL connection settings did not match the application configuration")
	}
}

func TestStartupFailures(t *testing.T) {
	for _, name := range []string{"PostgreSQL", "Redis"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			t.Run("already canceled", func(t *testing.T) {
				ctx, cancel := context.WithCancel(context.Background())
				cancel()
				init := initialize(name, "127.0.0.1:1", 2*time.Second)
				if err := init(ctx); !errors.Is(err, context.Canceled) {
					t.Fatal("expected cancellation before connecting")
				}
			})
			t.Run("connection refused", func(t *testing.T) {
				listener := listen(t)
				addr := listener.Addr().String()
				listener.Close()
				ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
				defer cancel()
				if err := initialize(name, addr, 2*time.Second)(ctx); err == nil ||
					!strings.HasPrefix(err.Error(), name+" startup connectivity check") {
					t.Fatal("expected a sanitized connectivity error")
				}
			})
			t.Run("startup deadline", func(t *testing.T) {
				listener := listen(t)
				init := initialize(name, listener.Addr().String(), 200*time.Millisecond)
				// The socket accepts TCP at the OS level but never speaks the service protocol.
				if err := init(context.Background()); !errors.Is(err, context.DeadlineExceeded) {
					t.Fatal("expected the configured startup deadline to expire")
				}
			})
		})
	}
}

func TestPostgresHandshakeCancellation(t *testing.T) {
	listener := listen(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() {
		conn, err := listener.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		// Hold the socket open during cancellation so only the client can
		// interrupt its blocked startup handshake.
		_ = conn.SetReadDeadline(time.Now().Add(2 * time.Second))
		var startup [8]byte
		if _, err := io.ReadFull(conn, startup[:]); err != nil {
			return
		}
		cancel()
		_, _ = conn.Read(startup[:])
	}()
	if err := initialize("PostgreSQL", listener.Addr().String(), 5*time.Second)(ctx); !errors.Is(err, context.Canceled) {
		t.Fatal("expected PostgreSQL handshake to stop on cancellation")
	}
}

func listen(t *testing.T) net.Listener {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { listener.Close() })
	return listener
}

func postgresSettings(addr string) config.Postgres {
	host, port, _ := net.SplitHostPort(addr)
	number, _ := strconv.Atoi(port)
	return config.Postgres{
		Host: host, Port: number, User: "test", Name: "test", TLSMode: "disable",
		MaxOpen: 2, MaxIdle: 1, ConnectTimeout: 5 * time.Second, StartupTimeout: 2 * time.Second,
	}
}

func initialize(name, addr string, startupTimeout time.Duration) func(context.Context) error {
	return func(ctx context.Context) error {
		if name == "PostgreSQL" {
			cfg := postgresSettings(addr)
			cfg.StartupTimeout = startupTimeout
			db, err := ConnectPostgres(ctx, cfg)
			if db != nil {
				db.Close()
			}
			return err
		}
		client, err := ConnectRedis(ctx, config.Redis{
			Address: addr, ConnectTimeout: 5 * time.Second, ReadTimeout: 5 * time.Second,
			WriteTimeout: 5 * time.Second, StartupTimeout: startupTimeout,
		})
		if client != nil {
			client.Close()
		}
		return err
	}
}
