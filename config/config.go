// Package config loads and validates application configuration from environment variables.
// Pretty barebones
package config

import (
	"fmt"
	"log/slog"
	"os"
	"strconv"
	"time"
)

const timeoutNotify time.Duration = 300 * time.Second

type Config struct {
	HTTP    HTTPConfig
	DB      DBConfig
	Gateway GatewayConfig
	// JWTSecret []byte
	// Auth AuthConfig
	// SMS  SMSConfig
}

type HTTPConfig struct {
	Address         string
	Port            int
	Timeout         time.Duration
	ShutdownTimeout time.Duration // must fit in stop_grace_period (docker-compose.yml)
}

type DBConfig struct {
	Address  string
	Port     int
	User     string
	Password Secret
	Name     string
	// connections int
	// dbname string
	// etc
}

type GatewayConfig struct {
	Address   string
	User      string
	Password  Secret
	AuthToken Secret
	//	AuthType  string
}

// generic struct, some providers use user,pass some token, some all 3

/*type AuthConfig struct {
	JWTSecret []byte
}*/

func NewConfig() (Config, error) {
	cfg := Config{
		HTTP: HTTPConfig{
			Address:         getEnv("HTTP_ADDRESS", "localhost"),
			Port:            getEnvInt("HTTP_PORT", 8080),
			Timeout:         time.Duration(getEnvInt("HTTP_TIMEOUT", 30)) * time.Second,
			ShutdownTimeout: time.Duration(getEnvInt("HTTP_SHUTDOWN_TIMEOUT", 15)) * time.Second,
		},
		DB: DBConfig{
			Address:  getEnv("DB_HOST", "localhost"),
			Port:     getEnvInt("DB_PORT", 5432),
			User:     os.Getenv("DB_USER"),         // no defaults, fail here if wrong db
			Password: Secret(os.Getenv("DB_PASS")), // no defaults, fail here if wrong db
			Name:     os.Getenv("DB_NAME"),         // no defaults, fail here if wrong db
		},
		Gateway: GatewayConfig{
			Address:   getEnv("GATEWAY_ADDRESS", "sms.real.gateway"),
			User:      getEnv("GATEWAY_USER", "user"),
			Password:  getEnvSecret("GATEWAY_PASS", "pass"),
			AuthToken: getEnvSecret("GATEWAY_TOKEN", "empty"),
		},
	}

	err := cfg.validate()
	if err != nil {
		return Config{}, err
	}

	slog.Debug("api config", "cfg", cfg)

	return cfg, nil
}

func (cfg Config) validate() error {
	// server stuff
	if cfg.HTTP.Address == "" {
		return fmt.Errorf("empty HTTP address")
	} // if for example localhost is allowed  stdlib ip check wont work and i dont want to do dns resolving here
	if cfg.HTTP.Port < 0 || cfg.HTTP.Port > 65535 {
		return fmt.Errorf("invalid HTTP port")
	}
	if cfg.HTTP.Timeout <= 0 {
		return fmt.Errorf("invalid HTTP timeout")
	}
	if cfg.HTTP.ShutdownTimeout <= 0 {
		return fmt.Errorf("invalid HTTP shutdown timeout")
	}
	if cfg.HTTP.Timeout > timeoutNotify {
		slog.Warn("timeout set over 5 minutes", "timeout", cfg.HTTP.Timeout)
	}

	// db stuff
	if cfg.DB.Address == "" {
		return fmt.Errorf("empty db address")
	}
	if cfg.DB.Port < 0 || cfg.DB.Port > 65535 {
		return fmt.Errorf("invalid db port")
	}
	if cfg.DB.User == "" {
		return fmt.Errorf("empty db user")
	}
	if cfg.DB.Password == "" {
		return fmt.Errorf("empty db password")
	}
	if cfg.DB.Name == "" {
		return fmt.Errorf("empty db name")
	}

	// gateway stuff
	if cfg.Gateway.Address == "" {
		return fmt.Errorf("empty gateway address")
	}
	if cfg.Gateway.User == "" {
		return fmt.Errorf("empty gateway user")
	}
	if cfg.Gateway.Password == "" {
		return fmt.Errorf("empty gateway password")
	}
	if cfg.Gateway.AuthToken == "" {
		return fmt.Errorf("empty gateway token")
	}

	return nil
}

func getEnv(key, defaultVal string) string {
	val := os.Getenv(key)
	if val != "" {
		return val
	}

	slog.Info("using default value for", "key", key, "value", defaultVal)
	return defaultVal
}

// getEnvSecret is like getEnv but never logs the default value.
func getEnvSecret(key, defaultVal string) Secret {
	val := os.Getenv(key)
	if val != "" {
		return Secret(val)
	}

	slog.Info("using default value for", "key", key)
	return Secret(defaultVal)
}

// getEnvInt returns -1 on parse failure so that validate() catches it as an invalid port/timeout.
// The parse error is logged here; validate() will surface a domain-level error to the caller.
// not the best solution but i was lazy and wanted to keep NewConfig cleaner and move error handling to validate
func getEnvInt(key string, defaultVal int) int {
	val := os.Getenv(key)
	if val != "" {
		num, err := strconv.Atoi(val)
		if err != nil {
			slog.Error("invalid integer conversion in", "key", key, "value", val)
			return -1
		}
		return num
	}

	slog.Info("using default value for", "key", key, "value", defaultVal)
	return defaultVal
}
