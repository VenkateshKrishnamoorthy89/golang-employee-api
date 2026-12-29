package database

import (
	"context"
	"crypto/tls"
	"net"

	"github.com/VenkateshKrishnamoorthy89/golang-employee-api/internal/config"
	"github.com/redis/go-redis/v9"
)

// ConnectRedis checks connectivity and transfers ownership of the client to the caller.
func ConnectRedis(ctx context.Context, cfg config.Redis) (*redis.Client, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	options := &redis.Options{
		Addr:                  cfg.Address,
		Username:              cfg.Username,
		Password:              cfg.Password,
		DialTimeout:           cfg.ConnectTimeout,
		ReadTimeout:           cfg.ReadTimeout,
		WriteTimeout:          cfg.WriteTimeout,
		PoolTimeout:           cfg.ReadTimeout,
		ContextTimeoutEnabled: true,
	}
	if cfg.TLS {
		host, _, _ := net.SplitHostPort(cfg.Address)
		options.TLSConfig = &tls.Config{
			MinVersion: tls.VersionTLS12,
			ServerName: host,
		}
		dialer := &tls.Dialer{
			NetDialer: &net.Dialer{Timeout: cfg.ConnectTimeout},
			Config:    options.TLSConfig,
		}
		options.Dialer = dialer.DialContext
	}
	client := redis.NewClient(options)
	startup, cancel := context.WithTimeout(ctx, cfg.StartupTimeout)
	defer cancel()
	if err := client.Ping(startup).Err(); err != nil {
		client.Close()
		return nil, dependencyError(startup, "Redis")
	}
	return client, nil
}
