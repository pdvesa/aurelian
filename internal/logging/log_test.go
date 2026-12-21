package logging

import (
	"bytes"
	"log/slog"
	"strings"
	"testing"
	"time"
)

func TestReadableDurations(t *testing.T) {
	t.Run("turns a duration into a Go duration string", func(t *testing.T) {
		attr := slog.Duration("duration", 1500*time.Microsecond)

		got := readableDurations(nil, attr)

		if got.Value.Kind() != slog.KindString {
			t.Fatalf("kind = %v, want string", got.Value.Kind())
		}
		if got.Key != "duration" || got.Value.String() != "1.5ms" {
			t.Errorf("attr = %v, want duration=1.5ms", got)
		}
	})

	t.Run("leaves other attributes unchanged", func(t *testing.T) {
		attr := slog.Int("status", 404)

		got := readableDurations(nil, attr)

		if !got.Equal(attr) {
			t.Errorf("attr = %v, want %v", got, attr)
		}
	})

	t.Run("writes the duration as a string in the JSON log, as NewSlogLogger wires it", func(t *testing.T) {
		buf := new(bytes.Buffer)
		handler := slog.NewJSONHandler(buf, &slog.HandlerOptions{ReplaceAttr: readableDurations})
		logger := slog.New(handler)

		logger.Info("request", "duration", 1500*time.Microsecond)

		want := `"duration":"1.5ms"`
		if !strings.Contains(buf.String(), want) {
			t.Errorf("log %q does not contain %s", buf.String(), want)
		}
	})
}
