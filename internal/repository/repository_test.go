package repository

import (
	"bytes"
	"log/slog"
	"runtime"
	"strings"
	"testing"
	"time"

	"aurelian/config"
)

/* HELPERS */

// testConfig returns a valid config; tests change the fields they care about.
func testConfig(httpTimeout time.Duration) config.Config {
	return config.Config{
		DB: config.DBConfig{
			Address: "127.0.0.1", Port: 5432, User: "u", Password: config.Secret("secret-pw"), Name: "db",
		},
		HTTP: config.HTTPConfig{Timeout: httpTimeout},
	}
}

// bufferLogger returns a debug-level logger that writes into the returned buffer.
func bufferLogger() (*slog.Logger, *bytes.Buffer) {
	var buf bytes.Buffer
	return slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug})), &buf
}

/* TESTS */

func TestPoolConfigSetsFixedLimits(t *testing.T) {
	pc, err := poolConfig(testConfig(10 * time.Second))
	if err != nil {
		t.Fatalf("poolConfig: %v", err)
	}

	// Literals on purpose: changing a limit must make this test fail (D15).
	if pc.MaxConns != 10 {
		t.Errorf("MaxConns = %d, want 10", pc.MaxConns)
	}
	if pc.MaxConnIdleTime != 5*time.Minute {
		t.Errorf("MaxConnIdleTime = %v, want 5m", pc.MaxConnIdleTime)
	}
	if pc.MaxConnLifetime != time.Hour {
		t.Errorf("MaxConnLifetime = %v, want 1h", pc.MaxConnLifetime)
	}
	if pc.ConnConfig.ConnectTimeout != 5*time.Second {
		t.Errorf("ConnectTimeout = %v, want 5s", pc.ConnConfig.ConnectTimeout)
	}
}

func TestPoolConfigStatementTimeoutIsHTTPTimeoutPlusMargin(t *testing.T) {
	tests := []struct {
		name        string
		httpTimeout time.Duration
		want        string
	}{
		{name: "10 s http timeout", httpTimeout: 10 * time.Second, want: "15000"},
		{name: "zero http timeout", httpTimeout: 0, want: "5000"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			pc, err := poolConfig(testConfig(tt.httpTimeout))
			if err != nil {
				t.Fatalf("poolConfig: %v", err)
			}
			got, ok := pc.ConnConfig.RuntimeParams["statement_timeout"]
			if !ok {
				t.Fatal("statement_timeout is not set")
			}
			if got != tt.want {
				t.Errorf("statement_timeout = %q, want %q", got, tt.want)
			}
		})
	}
}

// Port 1 has no listener, so the ping fails fast and we reach the logged ping error.
func TestNewPGXPoolPingFailureDoesNotLeakSpecialCredentials(t *testing.T) {
	const special = `p@ss:/%w0rd?#`
	cfg := testConfig(10 * time.Second)
	cfg.DB.Port = 1
	cfg.DB.User = "u@ser"
	cfg.DB.Password = config.Secret(special)
	log, buf := bufferLogger()

	pool, err := NewPGXPool(cfg, log)
	if err == nil {
		pool.Close()
		t.Fatal("expected error")
	}
	msg := err.Error()
	if !strings.Contains(msg, "db.Ping") {
		t.Fatalf("expected ping failure, got %q", msg)
	}
	if strings.Contains(msg, "pgxpool.ParseConfig") {
		t.Fatalf("URL parsing failed: %q", msg)
	}
	for name, out := range map[string]string{"error": msg, "log": buf.String()} {
		for _, leak := range []string{special, "p%40ss", "u%40ser:", "u@ser:"} {
			if strings.Contains(out, leak) {
				t.Errorf("%s leaked %q: %s", name, leak, out)
			}
		}
	}
}

func TestNewPGXPoolInvalidConfigDoesNotLeakSpecialPassword(t *testing.T) {
	const special = `p@ss:/%w0rd?#`
	cfg := testConfig(10 * time.Second)
	cfg.DB.Password = config.Secret(special)
	cfg.DB.Port = -1
	log, buf := bufferLogger()

	pool, err := NewPGXPool(cfg, log)
	if err == nil {
		pool.Close()
		t.Fatal("expected error")
	}
	if !strings.Contains(err.Error(), "pgxpool.ParseConfig") {
		t.Errorf("error %q does not mention pgxpool.ParseConfig", err)
	}
	if !strings.Contains(buf.String(), "invalid db config") {
		t.Errorf("log has no %q line: %s", "invalid db config", buf.String())
	}
	for name, out := range map[string]string{"error": err.Error(), "log": buf.String()} {
		for _, leak := range []string{special, "p%40ss", "p@ss"} {
			if strings.Contains(out, leak) {
				t.Errorf("%s leaked %q: %s", name, leak, out)
			}
		}
	}
}

func TestNewPGXPoolPanicsOnNilLogger(t *testing.T) {
	defer func() {
		got := recover()
		if got == nil {
			t.Fatal("expected panic for nil logger")
		}
		// Without the check, a nil dereference panics later, so make sure it is our panic.
		if _, isRuntime := got.(runtime.Error); isRuntime {
			t.Fatalf("panicked with a runtime error, not the nil-logger check: %v", got)
		}
	}()
	pool, err := NewPGXPool(testConfig(10*time.Second), nil)
	if err == nil {
		pool.Close()
	}
	t.Fatal("NewPGXPool returned without panicking")
}
