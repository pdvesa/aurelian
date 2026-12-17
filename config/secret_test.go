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

/* HELPERS */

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
		DB: DBConfig{Address: "h", User: "u", Password: Secret("db-" + rawSecret), Name: "n"},
	}
}

/* HELPERS */

// Only exported fields are covered: a Secret in an unexported field does leak,
// see notes.md > Known and accepted.
func TestExportedFieldsDoNotLeak(t *testing.T) {
	cfg := testConfig()
	configs := []struct {
		name string
		val  any
	}{
		{"cfg", cfg},
		{"cfgPtr", &cfg},
	}

	// loop thru %
	for _, verb := range []string{"%v", "%+v", "%#v"} {
		// loop thru configs
		for _, c := range configs {
			t.Run(verb+"/"+c.name, func(t *testing.T) {
				out := fmt.Sprintf(verb, c.val)
				if strings.Contains(out, rawSecret) {
					t.Fatalf("leaked %q in %q", rawSecret, out)
				}
			})
		}
	}
}

func TestSlogDoesNotLeak(t *testing.T) {
	cfg := testConfig()
	tests := []struct {
		name       string
		newHandler func(*bytes.Buffer) slog.Handler
	}{
		{"json", func(b *bytes.Buffer) slog.Handler { return slog.NewJSONHandler(b, nil) }},
		{"tint", func(b *bytes.Buffer) slog.Handler { return tint.NewHandler(b, &tint.Options{NoColor: true}) }},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var buf bytes.Buffer
			slog.New(tc.newHandler(&buf)).Info("x", "cfg", cfg, "cfgPtr", &cfg, "pw", Secret(rawSecret))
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
	encoded, err := json.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(encoded), rawSecret) {
		t.Fatalf("leaked: %s", encoded)
	}
	var decoded struct {
		DB struct{ Password string }
	}
	if err := json.Unmarshal(encoded, &decoded); err != nil {
		t.Fatal(err)
	}
	if decoded.DB.Password != "[REDACTED]" {
		t.Fatalf("password = %q", decoded.DB.Password)
	}
}

// TestSecretPrintsOnlyTheMarker guards Format: without it %d would print raw bytes as
// numbers and %t/%e/%U would print "%!t(...)" style output without the marker.
func TestSecretPrintsOnlyTheMarker(t *testing.T) {
	secret := Secret(rawSecret)
	for _, verb := range []string{"%s", "%v", "%+v", "%#v", "%q", "%d", "%x", "%X", "%o", "%b", "%t", "%e", "%U", "%10s", "%-10v"} {
		t.Run(verb, func(t *testing.T) {
			out := fmt.Sprintf(verb, secret)
			if strings.Contains(out, rawSecret) {
				t.Fatalf("%s leaked: %q", verb, out)
			}
			if !strings.Contains(out, "[REDACTED]") {
				t.Fatalf("%s missing marker: %q", verb, out)
			}
		})
	}
}

func TestSecretStaysHiddenInsideErrorsAndStructs(t *testing.T) {
	secret := Secret(rawSecret)
	tests := []struct {
		name string
		out  string
	}{
		{"inside fmt.Errorf with %d", fmt.Errorf("bad %d", secret).Error()},
		{"inside fmt.Errorf with %v", fmt.Errorf("%v", secret).Error()},
		{"in a struct field with %d", fmt.Sprintf("%d", struct{ P Secret }{secret})},
		{"in a struct field with %x", fmt.Sprintf("%x", struct{ P Secret }{secret})},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if strings.Contains(tc.out, rawSecret) {
				t.Fatalf("leaked %q in %q", rawSecret, tc.out)
			}
			if !strings.Contains(tc.out, "[REDACTED]") {
				t.Fatalf("missing marker in %q", tc.out)
			}
		})
	}
}

// TestSecretMethodsReturnTheMarker calls the methods directly: fmt prefers Format, so
// only direct calls fail if String/GoString are removed.
func TestSecretMethodsReturnTheMarker(t *testing.T) {
	secret := Secret(rawSecret)
	t.Run("String", func(t *testing.T) {
		if got := secret.String(); got != "[REDACTED]" {
			t.Fatalf("String = %q", got)
		}
	})
	t.Run("GoString", func(t *testing.T) {
		if got := secret.GoString(); got != "[REDACTED]" {
			t.Fatalf("GoString = %q", got)
		}
	})
	t.Run("MarshalText", func(t *testing.T) {
		got, err := secret.MarshalText()
		if err != nil || string(got) != "[REDACTED]" {
			t.Fatalf("MarshalText = %q, %v", got, err)
		}
	})
}

func TestSecretLogValue(t *testing.T) {
	t.Run("returns the marker as a string value", func(t *testing.T) {
		v := Secret(rawSecret).LogValue()
		if v.Kind() != slog.KindString || v.String() != "[REDACTED]" {
			t.Fatalf("LogValue = kind %v, %q", v.Kind(), v.String())
		}
	})

	// ReplaceAttr sees the attr after LogValuer resolution. If the Secret were not
	// resolved it would show up as KindLogValuer (or Any) and could leak in custom handlers.
	t.Run("handlers see a resolved string attr and not the raw value", func(t *testing.T) {
		kind := slog.Kind(-1)
		var buf bytes.Buffer
		handler := slog.NewTextHandler(&buf, &slog.HandlerOptions{ReplaceAttr: func(_ []string, a slog.Attr) slog.Attr {
			if a.Key == "pw" {
				kind = a.Value.Kind()
			}
			return a
		}})
		slog.New(handler).Info("x", "pw", Secret(rawSecret))
		if kind != slog.KindString {
			t.Fatalf("attr kind = %v, want KindString", kind)
		}
		if strings.Contains(buf.String(), rawSecret) {
			t.Fatalf("leaked: %s", buf.String())
		}
	})
}

func TestReveal(t *testing.T) {
	for _, v := range []string{rawSecret, `p@ss:/%w0rd`, ""} {
		if got := Secret(v).Reveal(); got != v {
			t.Fatalf("got %q want %q", got, v)
		}
	}
}
