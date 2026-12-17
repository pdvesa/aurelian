package config

import (
	"fmt"
	"io"
	"log/slog"
)

const redacted = "[REDACTED]"

// currently leaks on unexported struct fields
// something like println also breaks
// this is more of a convention thing than strictly blocking every exploit

// Secret is a string that redacts itself in fmt, slog and JSON/text encoding.
// Call Reveal() only where the value is actually used.
type Secret string

// String implements fmt.Stringer.
func (s Secret) String() string { return redacted }

// GoString implements fmt.GoStringer (used by %#v).
func (s Secret) GoString() string { return redacted }

// LogValue implements slog.LogValuer.
func (s Secret) LogValue() slog.Value { return slog.StringValue(redacted) }

// MarshalText implements encoding.TextMarshaler (used by encoding/json).
func (s Secret) MarshalText() ([]byte, error) { return []byte(redacted), nil }

// Reveal returns the underlying value. It is the only way to get at it.
func (s Secret) Reveal() string { return string(s) }

// Format implements fmt.Formatter so every verb, including wrong ones like %d, prints the redacted marker.
func (s Secret) Format(f fmt.State, _ rune) {
	if _, err := io.WriteString(f, redacted); err != nil {
		return // nothing useful to do if the writer fails
	}
}
