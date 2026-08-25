// Package config parses the process environment into validated application settings.
package config

import (
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/url"
	"strconv"
	"time"

	"github.com/caarlos0/env/v11"
)

const minimumSecretLength = 32

var errInvalidConfiguration = errors.New("invalid configuration")

// Config is validated process configuration. Construct it only with Load.
type Config struct {
	DatabaseURL   url.URL
	AppBaseURL    url.URL
	SMTPURL       url.URL
	SessionSecret Secret
	CSRFSecret    Secret
	Server        Server
	LogLevel      slog.Level
	Environment   string
	OTELService   string
	OTELEndpoint  string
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

// Secret is an opaque configuration secret that cannot be formatted accidentally.
type Secret struct {
	value string
}

// Bytes returns a copy suitable for a cryptographic operation.
func (s Secret) Bytes() []byte {
	return []byte(s.value)
}

type rawConfig struct {
	Host              string        `env:"HOST" envDefault:"127.0.0.1"`
	DatabaseURL       string        `env:"DATABASE_URL,required"`
	AppBaseURL        string        `env:"APP_BASE_URL,required"`
	SessionSecret     string        `env:"SESSION_SECRET,required"`
	CSRFSecret        string        `env:"CSRF_SECRET,required"`
	SMTPURL           string        `env:"SMTP_URL,required"`
	LogLevel          string        `env:"LOG_LEVEL" envDefault:"info"`
	Environment       string        `env:"ENVIRONMENT" envDefault:"development"`
	OTELService       string        `env:"OTEL_SERVICE_NAME" envDefault:"fueltracker"`
	OTELEndpoint      string        `env:"OTEL_EXPORTER_OTLP_ENDPOINT"`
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
	smtpURL, err := parseURL("SMTP_URL", raw.SMTPURL, "smtp", "smtps")
	if err != nil {
		return Config{}, err
	}
	if sessionError := validateSecret("SESSION_SECRET", raw.SessionSecret); sessionError != nil {
		return Config{}, sessionError
	}
	if csrfError := validateSecret("CSRF_SECRET", raw.CSRFSecret); csrfError != nil {
		return Config{}, csrfError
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
		DatabaseURL:   databaseURL,
		AppBaseURL:    appBaseURL,
		SMTPURL:       smtpURL,
		SessionSecret: Secret{value: raw.SessionSecret},
		CSRFSecret:    Secret{value: raw.CSRFSecret},
		LogLevel:      logLevel,
		Environment:   raw.Environment,
		OTELService:   raw.OTELService,
		OTELEndpoint:  raw.OTELEndpoint,
	}, nil
}

func parseURL(field, raw string, schemes ...string) (url.URL, error) {
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Host == "" {
		return url.URL{}, invalid(field)
	}
	for _, scheme := range schemes {
		if parsed.Scheme == scheme {
			return *parsed, nil
		}
	}
	return url.URL{}, invalid(field)
}

func validateSecret(field, value string) error {
	if len(value) < minimumSecretLength {
		return invalid(field)
	}
	return nil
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
		"Host":              "HOST",
		"Port":              "PORT",
		"DatabaseURL":       "DATABASE_URL",
		"AppBaseURL":        "APP_BASE_URL",
		"SessionSecret":     "SESSION_SECRET",
		"CSRFSecret":        "CSRF_SECRET",
		"SMTPURL":           "SMTP_URL",
		"ReadHeaderTimeout": "HTTP_READ_HEADER_TIMEOUT",
		"ReadTimeout":       "HTTP_READ_TIMEOUT",
		"WriteTimeout":      "HTTP_WRITE_TIMEOUT",
		"IdleTimeout":       "HTTP_IDLE_TIMEOUT",
		"ShutdownTimeout":   "HTTP_SHUTDOWN_TIMEOUT",
		"LogLevel":          "LOG_LEVEL",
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
