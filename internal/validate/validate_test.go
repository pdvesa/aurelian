package validate

import (
	"errors"
	"fmt"
	"strings"
	"testing"
)

// marker is put in rows that must fail so the leak check can find it in the error text.
const marker = "Zq9distinct"

// assertNoLeak is a regression guard: an error text must not contain the input,
// the marker, or any control or non-ASCII character from the input.
func assertNoLeak(t *testing.T, in string, err error) {
	t.Helper()
	text := err.Error()
	if in != "" && strings.Contains(text, in) {
		t.Errorf("error contains the input: %q", text)
	}
	if strings.Contains(text, marker) {
		t.Errorf("error contains the marker: %q", text)
	}
	for _, r := range in {
		if (r < 0x20 || r >= 0x7f) && strings.ContainsRune(text, r) {
			t.Errorf("error contains input character %+q: %q", r, text)
		}
	}
}

// printableASCII is every character from U+0020 to U+007E, in order.
func printableASCII() string {
	var b strings.Builder
	for r := rune(0x20); r <= 0x7e; r++ {
		b.WriteRune(r)
	}
	return b.String()
}

func TestName(t *testing.T) {
	ascii := "a" + printableASCII() + "b"
	tests := []struct {
		in      string
		want    string // expected result when wantErr is nil
		wantErr error
	}{
		// valid: trimming at the edges (ASCII and Unicode spaces)
		{in: "  Bob  ", want: "Bob"},
		{in: "\t \u00a0Bob\u3000\n", want: "Bob"},
		// valid: allowlist classes
		{in: ascii, want: ascii},                 // every printable ASCII character
		{in: "O\u2019Neil", want: "O\u2019Neil"}, // apostrophe U+2019
		{in: "J\u00e4\u00e4karhu \u00d6\u00f6 \u00c5\u00e5", want: "J\u00e4\u00e4karhu \u00d6\u00f6 \u00c5\u00e5"}, // accented Latin
		{in: "Stra\u00dfe \u1e9e", want: "Stra\u00dfe \u1e9e"},                                                     // sharp s, capital sharp s
		{in: "Nguy\u1ec5n V\u0103n \u0110\u1ea1t", want: "Nguy\u1ec5n V\u0103n \u0110\u1ea1t"},                     // Vietnamese
		{in: "\u0259li", want: "\u0259li"},                                                                         // schwa
		{in: "So\ufb01a \uff21lice \u1d00 \u2160 \u212a", want: "So\ufb01a \uff21lice \u1d00 \u2160 \u212a"},       // Latin lookalikes are allowed by D05
		// valid: length boundary
		{in: strings.Repeat("\u00e4", 255), want: strings.Repeat("\u00e4", 255)},

		// empty
		{in: "", wantErr: ErrNameEmpty},
		{in: "   ", wantErr: ErrNameEmpty},
		{in: "\t\n", wantErr: ErrNameEmpty},

		// too long (counted in characters, not bytes)
		{in: strings.Repeat("\u00e4", 256), wantErr: ErrNameTooLong},

		// forbidden: one row per class
		{in: marker + "\x00b", wantErr: ErrNameForbidden},      // NUL inside
		{in: marker + "\tb", wantErr: ErrNameForbidden},        // tab inside
		{in: marker + "a\u007fb", wantErr: ErrNameForbidden},   // DEL
		{in: marker + "a\u0080b", wantErr: ErrNameForbidden},   // C1 control
		{in: marker + "a\u200bb", wantErr: ErrNameForbidden},   // ZWSP (format char)
		{in: marker + "a\u202eb", wantErr: ErrNameForbidden},   // RLO (bidi control)
		{in: marker + "a\ufe0fb", wantErr: ErrNameForbidden},   // variation selector
		{in: marker + "Jose\u0301", wantErr: ErrNameForbidden}, // combining accent
		{in: marker + "a\u00a0b", wantErr: ErrNameForbidden},   // NBSP inside
		{in: marker + "\U0001F600", wantErr: ErrNameForbidden}, // emoji
		{in: marker + "\u4e2d", wantErr: ErrNameForbidden},     // CJK
		{in: marker + "\u0410lice", wantErr: ErrNameForbidden}, // Cyrillic A homoglyph
		{in: marker + "\u2018x", wantErr: ErrNameForbidden},    // left quote (only U+2019 is allowed)
		{in: marker + "a\xffb", wantErr: ErrNameForbidden},     // invalid UTF-8
	}
	for _, tc := range tests {
		t.Run(fmt.Sprintf("%+q", tc.in), func(t *testing.T) {
			got, err := Name(tc.in)
			if tc.wantErr != nil {
				if !errors.Is(err, tc.wantErr) {
					t.Fatalf("got %v, want %v", err, tc.wantErr)
				}
				assertNoLeak(t, tc.in, err)
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got != tc.want {
				t.Errorf("got %+q, want %+q", got, tc.want)
			}
			again, err := Name(got)
			if err != nil || again != got {
				t.Errorf("not idempotent: %+q -> %+q (%v)", got, again, err)
			}
		})
	}
}

func TestPhoneNumber(t *testing.T) {
	const fi = "+358401234567"
	max := "+" + strings.Repeat("1", 15)
	tests := []struct {
		in      string
		want    string // expected result when wantErr is nil
		wantErr error
	}{
		// valid: ASCII separators, 00 prefix, edges
		{in: "+358 40 123 4567", want: fi},
		{in: "00358 40 123 4567", want: fi},
		{in: "+358.40-123-4567", want: fi},
		{in: " +358 40 123 4567 ", want: fi},
		// valid: Unicode dashes (Pd) and the minus sign U+2212
		{in: "+358\u201040\u2011123\u20134567", want: fi},
		{in: "+358\u201440\u2015123\u22124567", want: fi},
		// valid: Unicode spaces
		{in: "+358\u00a040\u2009123\u202f4567", want: fi},
		{in: "+358\u300040 123 4567", want: fi},
		// valid: control whitespace
		{in: "+358\t40\n123\v4567", want: fi},
		{in: "+358\u008540 123 4567", want: fi}, // NEL
		// valid: format characters (Cf)
		{in: "\u202a+358 40 123 4567\u202c", want: fi},     // bidi embedding
		{in: "\u200e+358\u00ad40 123\u200b4567", want: fi}, // LRM, soft hyphen, ZWSP
		// valid: length boundary
		{in: max, want: max},
		// input cap: at most 128 bytes before normalization (no huge inputs)
		{in: fi + strings.Repeat(" ", 128-len(fi)), want: fi},
		{in: fi + strings.Repeat(" ", 129-len(fi)), wantErr: ErrNumberNotE164}, // would normalize to a valid number

		// not E.164
		{in: "", wantErr: ErrNumberNotE164},
		{in: "   ", wantErr: ErrNumberNotE164},
		{in: "040 123 4567", wantErr: ErrNumberNotE164},                    // national format
		{in: "+0123", wantErr: ErrNumberNotE164},                           // country code starts with 0
		{in: max + "1", wantErr: ErrNumberNotE164},                         // 16 digits
		{in: "+358 40 ABC", wantErr: ErrNumberNotE164},                     // letters
		{in: "+44 (0)20 7946 0958", wantErr: ErrNumberNotE164},             // parentheses are always rejected
		{in: "+1 (555) 123-4567", wantErr: ErrNumberNotE164},               // parentheses are always rejected
		{in: "+00358401234567", wantErr: ErrNumberNotE164},                 // + and 00 together
		{in: "+", wantErr: ErrNumberNotE164},                               // no digits
		{in: "00", wantErr: ErrNumberNotE164},                              // prefix only
		{in: "+\uff13\uff15\uff18\uff14\uff10", wantErr: ErrNumberNotE164}, // fullwidth digits
		{in: "+358/40 123 4567", wantErr: ErrNumberNotE164},                // slash is not formatting
	}
	for _, tc := range tests {
		t.Run(fmt.Sprintf("%+q", tc.in), func(t *testing.T) {
			got, err := PhoneNumber(tc.in)
			if tc.wantErr != nil {
				if !errors.Is(err, tc.wantErr) {
					t.Fatalf("got %v, want %v", err, tc.wantErr)
				}
				assertNoLeak(t, tc.in, err)
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got != tc.want {
				t.Errorf("got %q, want %q", got, tc.want)
			}
			again, err := PhoneNumber(got)
			if err != nil || again != got {
				t.Errorf("not idempotent: %q -> %q (%v)", got, again, err)
			}
		})
	}
}
