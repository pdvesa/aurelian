package config

import (
	"strings"
	"testing"
	"time"
)

// as long as the validation is barebones there is not much to test

/* HELPERS */

func validConfig() Config {
	return Config{
		HTTP: HTTPConfig{Address: "localhost", Port: 8080, Timeout: 30 * time.Second, ShutdownTimeout: 15 * time.Second},
		DB:   DBConfig{Address: "localhost", Port: 5432, User: "user", Password: "pass", Name: "db"},
		SMS:  SMSConfig{Provider: "dryrun"},
	}
}

// setEnv sets every key NewConfig reads to a fake value, so the real environment never leaks in;
// tests override single keys with t.Setenv afterwards.
func setEnv(t *testing.T) {
	t.Helper()
	env := map[string]string{
		"HTTP_ADDRESS": "fake-host", "HTTP_PORT": "9090", "HTTP_TIMEOUT": "20", "HTTP_SHUTDOWN_TIMEOUT": "",
		"DB_HOST": "fake-db", "DB_PORT": "5555", "DB_USER": "fake-user", "DB_PASS": "fake-pass", "DB_NAME": "fake-name",
		"SMS_PROVIDER": "dryrun",
	}
	for k, v := range env {
		t.Setenv(k, v)
	}
}

/* TESTS */

func TestValidate(t *testing.T) {
	tests := []struct {
		name   string
		change func(*Config)
		want   string
	}{
		{"valid", func(*Config) {}, ""},
		{"HTTP port 65535", func(c *Config) { c.HTTP.Port = 65535 }, ""},
		{"HTTP port 65536", func(c *Config) { c.HTTP.Port = 65536 }, "invalid HTTP port"},
		{"HTTP port -1", func(c *Config) { c.HTTP.Port = -1 }, "invalid HTTP port"},
		{"HTTP timeout -1", func(c *Config) { c.HTTP.Timeout = -1 }, "invalid HTTP timeout"},
		{"HTTP timeout 0", func(c *Config) { c.HTTP.Timeout = 0 }, "invalid HTTP timeout"},
		{"shutdown timeout 0", func(c *Config) { c.HTTP.ShutdownTimeout = 0 }, "invalid HTTP shutdown timeout"},
		{"shutdown timeout -1", func(c *Config) { c.HTTP.ShutdownTimeout = -1 }, "invalid HTTP shutdown timeout"},
		{"DB port 65536", func(c *Config) { c.DB.Port = 65536 }, "invalid db port"},
		{"empty HTTP address", func(c *Config) { c.HTTP.Address = "" }, "empty HTTP address"},
		{"empty DB address", func(c *Config) { c.DB.Address = "" }, "empty db address"},
		{"empty DB user", func(c *Config) { c.DB.User = "" }, "empty db user"},
		{"empty DB name", func(c *Config) { c.DB.Name = "" }, "empty db name"},
		{"empty DB password", func(c *Config) { c.DB.Password = "" }, "empty db password"},
		{"unknown SMS provider", func(c *Config) { c.SMS.Provider = "nope" }, `unknown SMS provider "nope"`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := validConfig()
			tt.change(&cfg)
			err := cfg.validate()
			got := ""
			if err != nil {
				got = err.Error()
			}
			if got != tt.want {
				t.Fatalf("validate() error = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestNewConfig(t *testing.T) {
	t.Run("values from env", func(t *testing.T) {
		setEnv(t)
		t.Setenv("HTTP_PORT", "9001")
		t.Setenv("HTTP_TIMEOUT", "20")
		t.Setenv("HTTP_SHUTDOWN_TIMEOUT", "7")
		cfg, err := NewConfig()
		if err != nil {
			t.Fatalf("NewConfig() error = %v", err)
		}
		if cfg.HTTP.Port != 9001 || cfg.HTTP.Timeout != 20*time.Second || cfg.HTTP.ShutdownTimeout != 7*time.Second {
			t.Fatalf("got %+v", cfg.HTTP)
		}
	})
	t.Run("address defaults to localhost", func(t *testing.T) {
		setEnv(t)
		t.Setenv("HTTP_ADDRESS", "")
		cfg, err := NewConfig()
		if err != nil {
			t.Fatalf("NewConfig() error = %v", err)
		}
		if cfg.HTTP.Address != "localhost" {
			t.Fatalf("Address = %q, want localhost", cfg.HTTP.Address)
		}
	})
	t.Run("shutdown timeout defaults to 15 seconds", func(t *testing.T) {
		setEnv(t)
		cfg, err := NewConfig()
		if err != nil {
			t.Fatalf("NewConfig() error = %v", err)
		}
		if cfg.HTTP.ShutdownTimeout != 15*time.Second {
			t.Fatalf("ShutdownTimeout = %v, want 15s", cfg.HTTP.ShutdownTimeout)
		}
	})
	t.Run("HTTP timeout defaults to 10 seconds", func(t *testing.T) {
		setEnv(t)
		t.Setenv("HTTP_TIMEOUT", "")
		cfg, err := NewConfig()
		if err != nil {
			t.Fatalf("NewConfig() error = %v", err)
		}
		if cfg.HTTP.Timeout != 10*time.Second {
			t.Fatalf("Timeout = %v, want 10s", cfg.HTTP.Timeout)
		}
	})
	t.Run("SMS provider defaults to dryrun", func(t *testing.T) {
		setEnv(t)
		t.Setenv("SMS_PROVIDER", "")
		cfg, err := NewConfig()
		if err != nil {
			t.Fatalf("NewConfig() error = %v", err)
		}
		if cfg.SMS.Provider != "dryrun" {
			t.Fatalf("Provider = %q, want dryrun", cfg.SMS.Provider)
		}
	})
	t.Run("number that isn't one", func(t *testing.T) {
		setEnv(t)
		t.Setenv("HTTP_SHUTDOWN_TIMEOUT", "abc")
		_, err := NewConfig()
		if err == nil || err.Error() != "invalid HTTP shutdown timeout" {
			t.Fatalf("NewConfig() error = %v, want invalid HTTP shutdown timeout", err)
		}
	})
	t.Run("missing database login", func(t *testing.T) {
		setEnv(t)
		t.Setenv("DB_USER", "")
		t.Setenv("DB_PASS", "")
		t.Setenv("DB_NAME", "")
		_, err := NewConfig()
		if err == nil || err.Error() != "empty db user" {
			t.Fatalf("NewConfig() error = %v, want empty db user", err)
		}
	})
	t.Run("debug log hides the password", func(t *testing.T) {
		const marker = "pw-Zq7-distinct"
		setEnv(t)
		t.Setenv("DB_PASS", marker)
		buf := captureDefaultLog(t)
		cfg, err := NewConfig()
		if err != nil {
			t.Fatalf("NewConfig() error = %v", err)
		}
		// The redaction must not cost us the real value: the pool needs it.
		if got := cfg.DB.Password.Reveal(); got != marker {
			t.Fatalf("DB password loaded from DB_PASS = %q, want %q", got, marker)
		}
		out := buf.String()
		if !strings.Contains(out, "api config") || !strings.Contains(out, "[REDACTED]") || strings.Contains(out, marker) {
			t.Fatalf("unexpected log: %s", out)
		}
	})
}
