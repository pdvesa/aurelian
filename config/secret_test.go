package config

import (
	"bytes"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
	"testing"

	"github.com/lmittmann/tint"
)

const rawSecret = "s3cr3t-value"

func captureDefaultLog(t *testing.T) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug})))
	t.Cleanup(func() { slog.SetDefault(prev) })
	return &buf
}

func testConfig() Config {
	return Config{
		DB:      DBConfig{Address: "h", User: "u", Password: Secret("db-" + rawSecret), Name: "n"},
		Gateway: GatewayConfig{Address: "g", User: "u", Password: Secret("gw-" + rawSecret), AuthToken: Secret("tok-" + rawSecret)},
	}
}

func TestSecretFormatting(t *testing.T) {
	s := Secret(rawSecret)
	for _, verb := range []string{"%s", "%v", "%+v", "%#v", "%q"} {
		t.Run(verb, func(t *testing.T) {
			out := fmt.Sprintf(verb, s)
			if strings.Contains(out, rawSecret) {
				t.Fatalf("%s leaked: %q", verb, out)
			}
			if verb != "%q" && !strings.Contains(out, "[REDACTED]") {
				t.Fatalf("%s missing marker: %q", verb, out)
			}
		})
	}
}

func TestStructsDoNotLeak(t *testing.T) {
	cfg := testConfig()
	db := DBConfig{Password: rawSecret}
	vals := []struct {
		name string
		val  any
	}{
		{"db", db}, {"dbPtr", &db}, {"cfg", cfg}, {"cfgPtr", &cfg},
	}
	for _, verb := range []string{"%v", "%+v", "%#v"} {
		for _, v := range vals {
			t.Run(verb+"/"+v.name, func(t *testing.T) {
				out := fmt.Sprintf(verb, v.val)
				for _, raw := range []string{rawSecret, "db-" + rawSecret, "gw-" + rawSecret, "tok-" + rawSecret} {
					if strings.Contains(out, raw) {
						t.Fatalf("leaked %q in %q", raw, out)
					}
				}
			})
		}
	}
}

func TestSlogDoesNotLeak(t *testing.T) {
	cfg := testConfig()
	tests := []struct {
		name string
		mk   func(*bytes.Buffer) slog.Handler
	}{
		{"text", func(b *bytes.Buffer) slog.Handler { return slog.NewTextHandler(b, nil) }},
		{"json", func(b *bytes.Buffer) slog.Handler { return slog.NewJSONHandler(b, nil) }},
		{"tint", func(b *bytes.Buffer) slog.Handler { return tint.NewHandler(b, &tint.Options{NoColor: true}) }},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var buf bytes.Buffer
			slog.New(tc.mk(&buf)).Info("x", "cfg", cfg, "cfgPtr", &cfg, "pw", Secret(rawSecret))
			if strings.Contains(buf.String(), rawSecret) {
				t.Fatalf("leaked: %s", buf.String())
			}
			if !strings.Contains(buf.String(), "[REDACTED]") {
				t.Fatalf("no marker: %s", buf.String())
			}
		})
	}
}

func TestJSONMarshalRedacts(t *testing.T) {
	cfg := testConfig()
	b, err := json.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), rawSecret) {
		t.Fatalf("leaked: %s", b)
	}
	var m struct {
		DB struct{ Password string }
	}
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	if m.DB.Password != "[REDACTED]" {
		t.Fatalf("password = %q", m.DB.Password)
	}
}

// TestSecretAllVerbs guards Format: without it %d would print raw bytes as numbers and
// %t/%e/%U would print "%!t(...)" style output without the marker.
func TestSecretAllVerbs(t *testing.T) {
	s := Secret(rawSecret)
	for _, verb := range []string{"%s", "%v", "%+v", "%#v", "%q", "%d", "%x", "%X", "%o", "%b", "%t", "%e", "%U", "%10s", "%-10v"} {
		t.Run(verb, func(t *testing.T) {
			out := fmt.Sprintf(verb, s)
			if strings.Contains(out, rawSecret) {
				t.Fatalf("%s leaked: %q", verb, out)
			}
			if !strings.Contains(out, "[REDACTED]") {
				t.Fatalf("%s missing marker: %q", verb, out)
			}
		})
	}
}

func TestSecretInErrorsAndStructs(t *testing.T) {
	s := Secret(rawSecret)
	outs := []string{
		fmt.Errorf("bad %d", s).Error(),
		fmt.Errorf("%v", s).Error(),
		fmt.Sprintf("%d", struct{ P Secret }{s}),
		fmt.Sprintf("%x", struct{ P Secret }{s}),
	}
	for _, out := range outs {
		if strings.Contains(out, rawSecret) || !strings.Contains(out, "[REDACTED]") {
			t.Fatalf("bad output %q", out)
		}
	}
}

// TestSecretMethodsDirect guards String, GoString and MarshalText (fmt prefers Format,
// so only direct calls fail if String/GoString are removed).
func TestSecretMethodsDirect(t *testing.T) {
	s := Secret(rawSecret)
	if got := s.String(); got != "[REDACTED]" {
		t.Fatalf("String = %q", got)
	}
	if got := s.GoString(); got != "[REDACTED]" {
		t.Fatalf("GoString = %q", got)
	}
	b, err := s.MarshalText()
	if err != nil || string(b) != "[REDACTED]" {
		t.Fatalf("MarshalText = %q, %v", b, err)
	}
}

// TestSecretLogValue guards LogValue, directly and through a slog handler.
func TestSecretLogValue(t *testing.T) {
	v := Secret(rawSecret).LogValue()
	if v.Kind() != slog.KindString || v.String() != "[REDACTED]" {
		t.Fatalf("LogValue = kind %v, %q", v.Kind(), v.String())
	}

	kind := slog.Kind(-1)
	var buf bytes.Buffer
	h := slog.NewTextHandler(&buf, &slog.HandlerOptions{ReplaceAttr: func(_ []string, a slog.Attr) slog.Attr {
		if a.Key == "pw" {
			kind = a.Value.Kind()
		}
		return a
	}})
	slog.New(h).Info("x", "pw", Secret(rawSecret))
	if kind != slog.KindString {
		t.Fatalf("attr kind = %v, want KindString", kind)
	}
	if strings.Contains(buf.String(), rawSecret) {
		t.Fatalf("leaked: %s", buf.String())
	}
}

func TestReveal(t *testing.T) {
	for _, v := range []string{rawSecret, `p@ss:/%w0rd`, ""} {
		if got := Secret(v).Reveal(); got != v {
			t.Fatalf("got %q want %q", got, v)
		}
	}
}

func TestGetEnvSecret(t *testing.T) {
	const key = "TEST_SECRET_KEY"
	t.Run("from env", func(t *testing.T) {
		buf := captureDefaultLog(t)
		t.Setenv(key, "from-env")
		if got := getEnvSecret(key, "the-default").Reveal(); got != "from-env" {
			t.Fatalf("got %q", got)
		}
		if strings.Contains(buf.String(), "from-env") || strings.Contains(buf.String(), "the-default") {
			t.Fatalf("leaked: %s", buf.String())
		}
	})
	t.Run("default", func(t *testing.T) {
		buf := captureDefaultLog(t)
		t.Setenv(key, "")
		if got := getEnvSecret(key, "the-default").Reveal(); got != "the-default" {
			t.Fatalf("got %q", got)
		}
		out := buf.String()
		if strings.Contains(out, "the-default") {
			t.Fatalf("leaked default: %s", out)
		}
		if !strings.Contains(out, key) {
			t.Fatalf("key not logged: %s", out)
		}
	})
}

func TestNewConfigSecrets(t *testing.T) {
	buf := captureDefaultLog(t)
	t.Setenv("DB_USER", "u")
	t.Setenv("DB_NAME", "n")
	t.Setenv("DB_PASS", "dbpass-xyz1")
	t.Setenv("GATEWAY_PASS", "gwpass-xyz2")
	t.Setenv("GATEWAY_TOKEN", "gwtoken-xyz3")
	cfg, err := NewConfig()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.DB.Password.Reveal() != "dbpass-xyz1" || cfg.Gateway.Password.Reveal() != "gwpass-xyz2" || cfg.Gateway.AuthToken.Reveal() != "gwtoken-xyz3" {
		t.Fatalf("secrets not loaded: %+v", cfg)
	}
	for _, raw := range []string{"dbpass-xyz1", "gwpass-xyz2", "gwtoken-xyz3"} {
		if strings.Contains(buf.String(), raw) {
			t.Fatalf("log leaked %q: %s", raw, buf.String())
		}
	}
}
