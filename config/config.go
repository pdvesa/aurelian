// Package config placeholder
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
	Address string
	Port    int
	Timeout time.Duration
}

type DBConfig struct {
	Address  string
	Port     int
	User     string
	Password string
	Name     string
	// connections int
	// dbname string
	// etc
}

type GatewayConfig struct {
	Address   string
	User      string
	Password  string
	AuthToken string
	//	AuthType  string
} // could make own type that doesnt print to console for secrets
// generic struct, some providers use user,pass some token, some all 3

/*type AuthConfig struct {
	JWTSecret []byte
}*/

func NewConfig() (Config, error) {
	cfg := Config{
		HTTP: HTTPConfig{
			Address: getEnv("HTTP_ADDRESS", "localhost"),
			Port:    getEnvInt("HTTP_PORT", 8080),
			Timeout: time.Duration(getEnvInt("HTTP_TIMEOUT", 30)) * time.Second,
		},
		DB: DBConfig{
			Address:  getEnv("DB_HOST", "localhost"),
			Port:     getEnvInt("DB_PORT", 5432),
			User:     getEnv("DB_USER", "user"),
			Password: getEnv("DB_PASS", "pass"),
			Name:     getEnv("DB_NAME", "db"),
		},
		Gateway: GatewayConfig{
			Address:   getEnv("GATEWAY_ADDRESS", "sms.real.gateway"),
			User:      getEnv("GATEWAY_USER", "user"),
			Password:  getEnv("GATEWAY_PASS", "pass"),
			AuthToken: getEnv("GATEWAY_TOKEN", "empty"),
		},
	}

	err := cfg.validate()
	if err != nil {
		return Config{}, err
	}

	slog.Debug("api config", "cfg", cfg) // output kinda garbo, breaks time.duration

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
	if cfg.HTTP.Timeout < 0 {
		return fmt.Errorf("invalid HTTP timeout")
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

	// gateway stuff
	// these checks like db ones could make more sense
	// i guess in reality we could ping the sms gateway to check validity
	if cfg.Gateway.Address == "" {
		return fmt.Errorf("empty gateway address")
	}
	if cfg.DB.User == "" {
		return fmt.Errorf("empty gateway user")
	}
	if cfg.DB.Password == "" {
		return fmt.Errorf("empty gateway password")
	}
	if cfg.Gateway.AuthToken == "" {
		return fmt.Errorf("empty gateway token")
	}

	return nil
} // barebones, return on first failure. could just fallback to defaults tbh...

func getEnv(key, defaultVal string) string {
	val := os.Getenv(key)
	if val != "" {
		return val
	}

	slog.Info("using default value for", "key", key, "value", defaultVal)
	return defaultVal
}

func getEnvInt(key string, defaultVal int) int {
	val := os.Getenv(key)
	if val != "" {
		num, err := strconv.Atoi(val)
		if err != nil {
			slog.Error("invalid integer conversion in", "key", key, "value", val)
			// this is getting bit magic number territory, indicates for validate that error happened here
			// not the best solution but i was lazy and wanted to keep NewConfig cleaner and move error handling to validate
			// it will be confusing as the error is first shown here but the actual problem for program will be visible in validate, ie. BAD DESIGN MONKE
			return -1
		}
		return num
	}

	slog.Info("using default value for", "key", key, "value", defaultVal)
	return defaultVal
}
