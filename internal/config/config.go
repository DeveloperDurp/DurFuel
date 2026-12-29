// Package config parses the process environment into validated application settings.
package config

import (
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/mail"
	"net/url"
	"slices"
	"strconv"
	"time"

	"github.com/caarlos0/env/v11"
)

var errInvalidConfiguration = errors.New("invalid configuration")

// Config is validated process configuration. Construct it only with Load.
type Config struct {
	DatabaseURL url.URL
	AppBaseURL  url.URL
	SMTPURL     url.URL
	SMTPFrom    string
	Server      Server
	LogLevel    slog.Level
}

// Server contains HTTP listener and lifecycle settings.
type Server struct {
	Address           string
	ReadHeaderTimeout time.Duration
	ReadTimeout       time.Duration
	WriteTimeout      time.Duration
	IdleTimeout       time.Duration
	ShutdownTimeout   time.Duration
}

type rawConfig struct {
	Host              string        `env:"HOST" envDefault:"127.0.0.1"`
	DatabaseURL       string        `env:"DATABASE_URL,required"`
	AppBaseURL        string        `env:"APP_BASE_URL,required"`
	SMTPFrom          string        `env:"SMTP_FROM" envDefault:"noreply@localhost"`
	SMTPURL           string        `env:"SMTP_URL,required"`
	LogLevel          string        `env:"LOG_LEVEL" envDefault:"info"`
	ReadHeaderTimeout time.Duration `env:"HTTP_READ_HEADER_TIMEOUT" envDefault:"5s"`
	ReadTimeout       time.Duration `env:"HTTP_READ_TIMEOUT" envDefault:"15s"`
	WriteTimeout      time.Duration `env:"HTTP_WRITE_TIMEOUT" envDefault:"30s"`
	IdleTimeout       time.Duration `env:"HTTP_IDLE_TIMEOUT" envDefault:"60s"`
	ShutdownTimeout   time.Duration `env:"HTTP_SHUTDOWN_TIMEOUT" envDefault:"20s"`
	Port              int           `env:"PORT" envDefault:"8080"`
}

// Load parses the environment once and validates all externally supplied values.
func Load() (Config, error) {
	var raw rawConfig
	if err := env.Parse(&raw); err != nil {
		if field, ok := parseErrorField(err); ok {
			return Config{}, invalid(environmentName(field))
		}
		return Config{}, fmt.Errorf("parse configuration: %w", err)
	}

	return parse(raw)
}

func DatabaseURLFromEnvironment() (url.URL, error) {
	var raw struct {
		DatabaseURL string `env:"DATABASE_URL,required"`
	}
	if err := env.Parse(&raw); err != nil {
		return url.URL{}, fmt.Errorf("parse migration configuration: %w", err)
	}
	return parseURL("DATABASE_URL", raw.DatabaseURL, "postgres", "postgresql")
}

func parse(raw rawConfig) (Config, error) {
	if raw.Host == "" {
		return Config{}, invalid("HOST")
	}
	if raw.Port < 1 || raw.Port > 65535 {
		return Config{}, invalid("PORT")
	}

	databaseURL, err := parseURL("DATABASE_URL", raw.DatabaseURL, "postgres", "postgresql")
	if err != nil {
		return Config{}, err
	}
	appBaseURL, err := parseURL("APP_BASE_URL", raw.AppBaseURL, "http", "https")
	if err != nil {
		return Config{}, err
	}
	smtpURL, err := parseURL("SMTP_URL", raw.SMTPURL, "smtp")
	if err != nil {
		return Config{}, err
	}
	from, err := mail.ParseAddress(raw.SMTPFrom)
	if err != nil || from.Address != raw.SMTPFrom {
		return Config{}, invalid("SMTP_FROM")
	}
	if durationError := validateDurations(raw); durationError != nil {
		return Config{}, durationError
	}

	var logLevel slog.Level
	if logLevelError := logLevel.UnmarshalText([]byte(raw.LogLevel)); logLevelError != nil {
		return Config{}, invalid("LOG_LEVEL")
	}

	return Config{
		Server: Server{
			Address:           net.JoinHostPort(raw.Host, strconv.Itoa(raw.Port)),
			ReadHeaderTimeout: raw.ReadHeaderTimeout,
			ReadTimeout:       raw.ReadTimeout,
			WriteTimeout:      raw.WriteTimeout,
			IdleTimeout:       raw.IdleTimeout,
			ShutdownTimeout:   raw.ShutdownTimeout,
		},
		DatabaseURL: databaseURL,
		AppBaseURL:  appBaseURL,
		SMTPURL:     smtpURL,
		SMTPFrom:    from.Address,
		LogLevel:    logLevel,
	}, nil
}

func parseURL(field, raw string, schemes ...string) (url.URL, error) {
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Hostname() == "" {
		return url.URL{}, invalid(field)
	}
	if !slices.Contains(schemes, parsed.Scheme) {
		return url.URL{}, invalid(field)
	}
	return *parsed, nil
}

func validateDurations(raw rawConfig) error {
	durations := []struct {
		field string
		value time.Duration
	}{
		{field: "HTTP_READ_HEADER_TIMEOUT", value: raw.ReadHeaderTimeout},
		{field: "HTTP_READ_TIMEOUT", value: raw.ReadTimeout},
		{field: "HTTP_WRITE_TIMEOUT", value: raw.WriteTimeout},
		{field: "HTTP_IDLE_TIMEOUT", value: raw.IdleTimeout},
		{field: "HTTP_SHUTDOWN_TIMEOUT", value: raw.ShutdownTimeout},
	}
	for _, duration := range durations {
		if duration.value <= 0 {
			return invalid(duration.field)
		}
	}
	return nil
}

func invalid(field string) error {
	return fmt.Errorf("%w: %s", errInvalidConfiguration, field)
}

func environmentName(field string) string {
	names := map[string]string{
		"Port":              "PORT",
		"ReadHeaderTimeout": "HTTP_READ_HEADER_TIMEOUT",
		"ReadTimeout":       "HTTP_READ_TIMEOUT",
		"WriteTimeout":      "HTTP_WRITE_TIMEOUT",
		"IdleTimeout":       "HTTP_IDLE_TIMEOUT",
		"ShutdownTimeout":   "HTTP_SHUTDOWN_TIMEOUT",
	}
	return names[field]
}

func parseErrorField(err error) (string, bool) {
	var aggregate env.AggregateError
	if errors.As(err, &aggregate) {
		for _, nested := range aggregate.Errors {
			if field, ok := parseErrorField(nested); ok {
				return field, true
			}
		}
	}

	var parseError env.ParseError
	if errors.As(err, &parseError) {
		return parseError.Name, true
	}
	return "", false
}
