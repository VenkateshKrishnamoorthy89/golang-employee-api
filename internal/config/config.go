package config

import (
	"errors"
	"fmt"
	"io/fs"
	"net"
	"os"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/joho/godotenv"
)

type Config struct {
	HTTPAddress string
	Postgres    Postgres
	Redis       Redis
	JWT         JWT
}

type Postgres struct {
	Host           string
	Port           int
	User           string
	Password       string
	Name           string
	TLSMode        string
	TLSRootCert    string
	MaxOpen        int
	MaxIdle        int
	MaxLifetime    time.Duration
	MaxIdleTime    time.Duration
	ConnectTimeout time.Duration
	StartupTimeout time.Duration
}

type Redis struct {
	Address        string
	Username       string
	Password       string
	TLS            bool
	ConnectTimeout time.Duration
	ReadTimeout    time.Duration
	WriteTimeout   time.Duration
	StartupTimeout time.Duration
}

type JWT struct {
	Secret     string
	Issuer     string
	Audience   string
	AccessTTL  time.Duration
	RefreshTTL time.Duration
}

func Load() (Config, error) {
	if err := loadDotEnv(); err != nil {
		return Config{}, err
	}
	return readConfig(os.Getenv)
}

// LoadPostgres reads only the settings needed by PostgreSQL-only commands.
func LoadPostgres() (Postgres, error) {
	if err := loadDotEnv(); err != nil {
		return Postgres{}, err
	}
	p := settings{get: os.Getenv}
	cfg := readPostgres(&p)
	return cfg, p.err
}

func loadDotEnv() error {
	if err := godotenv.Load(); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return errors.New("could not read .env configuration")
	}
	return nil
}

func readConfig(get func(string) string) (Config, error) {
	p := settings{get: get}
	httpHost := p.host("SERVER_HOST", "127.0.0.1")
	httpPort := p.integer("SERVER_PORT", "8080", 1, 65535)

	cfg := Config{
		HTTPAddress: net.JoinHostPort(httpHost, strconv.Itoa(httpPort)),
		Postgres:    readPostgres(&p),
		Redis:       readRedis(&p),
		JWT: JWT{
			Secret:     p.required("JWT_SECRET"),
			Issuer:     p.required("JWT_ISSUER"),
			Audience:   p.required("JWT_AUDIENCE"),
			AccessTTL:  p.duration("JWT_ACCESS_TTL", "15m", time.Second),
			RefreshTTL: p.duration("JWT_REFRESH_TTL", "168h", time.Second),
		},
	}
	if len(cfg.JWT.Secret) < 32 {
		p.invalid("JWT_SECRET", "must contain at least 32 bytes of securely generated key material")
	}
	if cfg.JWT.RefreshTTL <= cfg.JWT.AccessTTL {
		p.invalid("JWT_REFRESH_TTL", "must be longer than JWT_ACCESS_TTL")
	}

	if p.err != nil {
		return Config{}, p.err
	}
	return cfg, nil
}

func readPostgres(p *settings) Postgres {
	cfg := Postgres{
		Host:           p.host("DB_HOST", "127.0.0.1"),
		Port:           p.integer("DB_PORT", "5432", 1, 65535),
		User:           p.required("DB_USER"),
		Password:       p.required("DB_PASSWORD"),
		Name:           p.required("DB_NAME"),
		TLSMode:        p.value("DB_SSLMODE", "verify-full"),
		TLSRootCert:    p.get("DB_SSLROOTCERT"),
		MaxOpen:        p.integer("DB_MAX_OPEN_CONNS", "10", 1, 65535),
		MaxIdle:        p.integer("DB_MAX_IDLE_CONNS", "5", 0, 65535),
		MaxLifetime:    p.duration("DB_CONN_MAX_LIFETIME", "30m", time.Nanosecond),
		MaxIdleTime:    p.duration("DB_CONN_MAX_IDLE_TIME", "5m", time.Nanosecond),
		ConnectTimeout: p.duration("DB_CONNECT_TIMEOUT", "5s", time.Second),
		StartupTimeout: p.duration("DB_STARTUP_TIMEOUT", "5s", time.Nanosecond),
	}
	switch cfg.TLSMode {
	case "disable", "require", "verify-ca", "verify-full":
	default:
		p.invalid("DB_SSLMODE", "must be disable, require, verify-ca or verify-full")
	}
	if strings.ContainsFunc(cfg.TLSRootCert, unicode.IsControl) {
		p.invalid("DB_SSLROOTCERT", "must not contain control characters")
	}
	if cfg.TLSRootCert == "system" && cfg.TLSMode != "verify-full" {
		p.invalid("DB_SSLMODE", "must be verify-full when DB_SSLROOTCERT is system")
	}
	if cfg.MaxIdle > cfg.MaxOpen {
		p.invalid("DB_MAX_IDLE_CONNS", "must not exceed DB_MAX_OPEN_CONNS")
	}
	if cfg.ConnectTimeout%time.Second != 0 {
		p.invalid("DB_CONNECT_TIMEOUT", "must be a whole number of seconds")
	}
	return cfg
}

func readRedis(p *settings) Redis {
	cfg := Redis{
		Address:        p.value("REDIS_ADDR", "127.0.0.1:6379"),
		Username:       p.get("REDIS_USERNAME"),
		Password:       p.get("REDIS_PASSWORD"),
		TLS:            p.boolean("REDIS_TLS", "true"),
		ConnectTimeout: p.duration("REDIS_CONNECT_TIMEOUT", "5s", time.Nanosecond),
		ReadTimeout:    p.duration("REDIS_READ_TIMEOUT", "3s", time.Nanosecond),
		WriteTimeout:   p.duration("REDIS_WRITE_TIMEOUT", "3s", time.Nanosecond),
		StartupTimeout: p.duration("REDIS_STARTUP_TIMEOUT", "5s", time.Nanosecond),
	}
	host, port, err := net.SplitHostPort(cfg.Address)
	number, numberErr := strconv.Atoi(port)
	if err != nil || !validHost(host) || numberErr != nil || number < 1 || number > 65535 {
		p.invalid("REDIS_ADDR", "must be a host and TCP port")
	}
	if cfg.Username != "" && strings.TrimSpace(cfg.Password) == "" {
		p.invalid("REDIS_PASSWORD", "is required when REDIS_USERNAME is set")
	}
	return cfg
}

type settings struct {
	get func(string) string
	err error
}

func (p *settings) invalid(key, rule string) {
	if p.err == nil {
		p.err = fmt.Errorf("%s %s", key, rule)
	}
}

func (p *settings) value(key, fallback string) string {
	if value := p.get(key); value != "" {
		return value
	}
	return fallback
}

func (p *settings) required(key string) string {
	value := p.get(key)
	if strings.TrimSpace(value) == "" {
		p.invalid(key, "is required")
	} else if strings.ContainsFunc(value, unicode.IsControl) {
		p.invalid(key, "must not contain control characters")
	}
	return value
}

func (p *settings) integer(key, fallback string, min, max int) int {
	value, err := strconv.Atoi(p.value(key, fallback))
	if err != nil || value < min || value > max {
		p.invalid(key, fmt.Sprintf("must be an integer from %d to %d", min, max))
	}
	return value
}

func (p *settings) duration(key, fallback string, min time.Duration) time.Duration {
	value, err := time.ParseDuration(p.value(key, fallback))
	if err != nil || value < min {
		p.invalid(key, fmt.Sprintf("must be a duration of at least %s", min))
	}
	return value
}

func (p *settings) boolean(key, fallback string) bool {
	switch p.value(key, fallback) {
	case "true":
		return true
	case "false":
		return false
	default:
		p.invalid(key, "must be true or false")
		return false
	}
}

func (p *settings) host(key, fallback string) string {
	value := p.value(key, fallback)
	if !validHost(value) {
		p.invalid(key, "must be a hostname or IP address")
	}
	return value
}

func validHost(value string) bool {
	if net.ParseIP(value) != nil {
		return true
	}
	return value != "" && !strings.ContainsFunc(value, func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '.' || r == '-')
	})
}
