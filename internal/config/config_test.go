package config

import (
	"strings"
	"testing"
	"time"
)

func validEnv() map[string]string {
	return map[string]string{
		"DB_USER":      "test-app",
		"DB_PASSWORD":  strings.Repeat("p", 8),
		"DB_NAME":      "test-db",
		"JWT_SECRET":   strings.Repeat("x", 32),
		"JWT_ISSUER":   "test-issuer",
		"JWT_AUDIENCE": "test-audience",
	}
}

func configFrom(values map[string]string) (Config, error) {
	return readConfig(func(key string) string { return values[key] })
}

func TestConfigDefaults(t *testing.T) {
	cfg, err := configFrom(validEnv())
	if err != nil {
		t.Fatal(err)
	}
	if cfg.HTTPAddress != "127.0.0.1:8080" || cfg.Postgres.Port != 5432 ||
		cfg.Postgres.TLSMode != "verify-full" || cfg.Postgres.MaxOpen != 10 ||
		cfg.Postgres.MaxIdle != 5 || cfg.Postgres.ConnectTimeout != 5*time.Second ||
		cfg.Postgres.StartupTimeout != 5*time.Second || cfg.Postgres.MaxLifetime != 30*time.Minute ||
		cfg.Postgres.MaxIdleTime != 5*time.Minute {
		t.Fatal("unexpected HTTP or PostgreSQL defaults")
	}
	if cfg.Redis.Address != "127.0.0.1:6379" || !cfg.Redis.TLS ||
		cfg.Redis.ConnectTimeout != 5*time.Second || cfg.Redis.ReadTimeout != 3*time.Second ||
		cfg.Redis.WriteTimeout != 3*time.Second || cfg.Redis.StartupTimeout != 5*time.Second {
		t.Fatal("unexpected Redis defaults")
	}
	if cfg.JWT.AccessTTL != 15*time.Minute || cfg.JWT.RefreshTTL != 7*24*time.Hour {
		t.Fatal("unexpected JWT defaults")
	}
}

func TestConfigOverrides(t *testing.T) {
	env := validEnv()
	env["SERVER_HOST"] = "::1"
	env["SERVER_PORT"] = "8090"
	env["DB_HOST"] = "::1"
	env["DB_SSLMODE"] = "disable"
	env["DB_SSLROOTCERT"] = "test path/ca.crt"
	env["DB_MAX_OPEN_CONNS"] = "3"
	env["DB_MAX_IDLE_CONNS"] = "0"
	env["REDIS_ADDR"] = "[::1]:6380"
	env["REDIS_TLS"] = "false"
	env["JWT_ACCESS_TTL"] = "10m"
	env["JWT_REFRESH_TTL"] = "1h"
	cfg, err := configFrom(env)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.HTTPAddress != "[::1]:8090" || cfg.Postgres.Host != "::1" ||
		cfg.Postgres.TLSMode != "disable" || cfg.Postgres.TLSRootCert != env["DB_SSLROOTCERT"] || cfg.Postgres.MaxOpen != 3 ||
		cfg.Postgres.MaxIdle != 0 || cfg.Redis.Address != "[::1]:6380" ||
		cfg.Redis.TLS || cfg.JWT.AccessTTL != 10*time.Minute || cfg.JWT.RefreshTTL != time.Hour {
		t.Fatal("configuration overrides were not applied")
	}
}

func TestConfigRejectsInvalidValues(t *testing.T) {
	cases := []struct {
		name  string
		key   string
		value string
		want  string
	}{
		{"missing database user", "DB_USER", "", "DB_USER"},
		{"missing database name", "DB_NAME", "", "DB_NAME"},
		{"missing database password", "DB_PASSWORD", "", "DB_PASSWORD"},
		{"invalid database host", "DB_HOST", "https://localhost", "DB_HOST"},
		{"invalid listen host", "SERVER_HOST", "bad host", "SERVER_HOST"},
		{"out of range listen port", "SERVER_PORT", "65536", "SERVER_PORT"},
		{"zero postgres port", "DB_PORT", "0", "DB_PORT"},
		{"nonnumeric port", "DB_PORT", "invalid", "DB_PORT"},
		{"malformed pool size", "DB_MAX_OPEN_CONNS", "invalid", "DB_MAX_OPEN_CONNS"},
		{"zero open pool size", "DB_MAX_OPEN_CONNS", "0", "DB_MAX_OPEN_CONNS"},
		{"negative idle pool size", "DB_MAX_IDLE_CONNS", "-1", "DB_MAX_IDLE_CONNS"},
		{"idle exceeds open", "DB_MAX_IDLE_CONNS", "11", "DB_MAX_IDLE_CONNS"},
		{"nonpositive max lifetime", "DB_CONN_MAX_LIFETIME", "0s", "DB_CONN_MAX_LIFETIME"},
		{"invalid max idle time", "DB_CONN_MAX_IDLE_TIME", "5", "DB_CONN_MAX_IDLE_TIME"},
		{"nonpositive DB startup timeout", "DB_STARTUP_TIMEOUT", "-1s", "DB_STARTUP_TIMEOUT"},
		{"fractional DB connect timeout", "DB_CONNECT_TIMEOUT", "1.2s", "DB_CONNECT_TIMEOUT"},
		{"invalid TLS mode", "DB_SSLMODE", "prefer", "DB_SSLMODE"},
		{"invalid TLS root certificate setting", "DB_SSLROOTCERT", "bad\npath", "DB_SSLROOTCERT"},
		{"secret missing", "JWT_SECRET", "", "JWT_SECRET"},
		{"secret too short", "JWT_SECRET", "short", "JWT_SECRET"},
		{"issuer missing", "JWT_ISSUER", "", "JWT_ISSUER"},
		{"audience missing", "JWT_AUDIENCE", "", "JWT_AUDIENCE"},
		{"invalid access TTL", "JWT_ACCESS_TTL", "1", "JWT_ACCESS_TTL"},
		{"subsecond access TTL", "JWT_ACCESS_TTL", "999ms", "JWT_ACCESS_TTL"},
		{"zero refresh TTL", "JWT_REFRESH_TTL", "0s", "JWT_REFRESH_TTL"},
		{"refresh TTL too short", "JWT_REFRESH_TTL", "5m", "JWT_REFRESH_TTL"},
		{"Redis scheme rejected", "REDIS_ADDR", "redis://localhost:6379", "REDIS_ADDR"},
		{"Redis port missing", "REDIS_ADDR", "localhost", "REDIS_ADDR"},
		{"Redis port not numeric", "REDIS_ADDR", "localhost:redis", "REDIS_ADDR"},
		{"Redis port out of range", "REDIS_ADDR", "localhost:65536", "REDIS_ADDR"},
		{"Redis empty host", "REDIS_ADDR", ":6379", "REDIS_ADDR"},
		{"Redis ACL password required", "REDIS_USERNAME", "test-app", "REDIS_PASSWORD"},
		{"invalid Redis TLS flag", "REDIS_TLS", "yes", "REDIS_TLS"},
		{"invalid Redis connect timeout", "REDIS_CONNECT_TIMEOUT", "-3s", "REDIS_CONNECT_TIMEOUT"},
		{"invalid Redis read timeout", "REDIS_READ_TIMEOUT", "0s", "REDIS_READ_TIMEOUT"},
		{"invalid Redis write timeout", "REDIS_WRITE_TIMEOUT", "bad", "REDIS_WRITE_TIMEOUT"},
		{"invalid Redis startup timeout", "REDIS_STARTUP_TIMEOUT", "0s", "REDIS_STARTUP_TIMEOUT"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			env := validEnv()
			env[tc.key] = tc.value
			_, err := configFrom(env)
			if err == nil || !strings.HasPrefix(err.Error(), tc.want+" ") {
				t.Fatalf("expected validation error for %s", tc.want)
			}
		})
	}
}

func TestConfigErrorsExcludeValues(t *testing.T) {
	for _, key := range []string{"REDIS_ADDR", "DB_SSLMODE", "JWT_SECRET", "DB_PASSWORD"} {
		t.Run(key, func(t *testing.T) {
			t.Parallel()
			env := validEnv()
			const marker = "private-value"
			env[key] = marker + "\n"
			_, err := configFrom(env)
			if err == nil || strings.Contains(err.Error(), marker) ||
				strings.Contains(err.Error(), env["DB_PASSWORD"]) ||
				strings.Contains(err.Error(), env["JWT_SECRET"]) {
				t.Fatal("expected a sanitized validation error")
			}
		})
	}
}
