package validate

import (
	"errors"
	"strings"
	"testing"
)

func TestName(t *testing.T) {
	valid := []struct{ name, in, want string }{
		{"trimmed", "  Bob  ", "Bob"},
		{"trims spaces", "  Team  ", "Team"},
		{"tab and newline trimmed", "\tBob\n", "Bob"},
		{"trims tab and newline", "\tTeam\n", "Team"},
		{"255 multibyte runes", strings.Repeat("ä", 255), strings.Repeat("ä", 255)},
		{"leading ZWJ", "\u200dBob", "\u200dBob"},
		{"leading zero width joiner", "\u200dTeam", "\u200dTeam"},
		{"Persian name with ZWNJ", "می\u200cخواهم", "می\u200cخواهم"},
		{"LRM and RLM", "a\u200eb\u200fc", "a\u200eb\u200fc"},
	}
	for _, tc := range valid {
		t.Run("valid "+tc.name, func(t *testing.T) {
			got, err := Name(tc.in)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got != tc.want {
				t.Errorf("got %q, want %q", got, tc.want)
			}
		})
	}

	const marker = "Zq9distinct"
	const distinctive = "zq9Xv-leak"
	invalid := []struct{ name, in string }{
		{"whitespace only", "   "},
		{"empty", ""},
		{"256 multibyte runes", strings.Repeat("ä", 256)},
		{"too long with marker", marker + strings.Repeat("a", 256)},
		{"NUL", marker + "\x00b"},
		{"tab inside", marker + "\tb"},
		{"newline inside", marker + "\nb"},
		{"only ZWSP", "\u200b"},
		{"ZWSP inside", marker + "\u200b"},
		{"RLO", marker + "\u202e" + "b"},
		{"LRI", marker + "\u2066" + "b"},
		{"line separator", marker + "\u2028" + "b"},
		{"BOM inside", marker + "\ufeff" + "b"},
		{"word joiner", marker + "\u2060" + "b"},
		{"only ZWJ", "\u200d"},
		{"NUL inside", "a\x00b"},
		{"tab inside short", "a\tb"},
		{"newline inside short", "a\nb"},
		{"distinctive with control char", distinctive + "\x01" + distinctive},
		{"tab and newline only", "\t\n"},
		{"bidi override inside", "a\u202eb"},
		{"bidi isolate inside", "a\u2066b"},
		{"line separator inside", "a\u2028b"},
		{"BOM inside short", "a\ufeffb"},
		{"distinctive too long", distinctive + strings.Repeat("a", 256)},
		{"distinctive with bidi override", distinctive + "\u202e" + distinctive},
		{"distinctive with zero width space", distinctive + "\u200b" + distinctive},
		{"distinctive with BOM", distinctive + "\ufeff" + distinctive},
		{"distinctive with line separator", distinctive + "\u2028" + distinctive},
	}
	for _, tc := range invalid {
		t.Run("invalid "+tc.name, func(t *testing.T) {
			_, err := Name(tc.in)
			if err == nil {
				t.Fatal("expected error, got nil")
			}
			for _, leak := range []string{"ä", marker, distinctive, "\u200b", "\u200d", "\u202e", "\u2066", "\u2028", "\ufeff", "\u2060"} {
				if strings.Contains(err.Error(), leak) {
					t.Errorf("error leaks input value %q: %q", leak, err.Error())
				}
			}
		})
	}
}

func TestNameReasons(t *testing.T) {
	cases := []struct {
		in   string
		want error
	}{
		{"\u200b", ErrNameForbidden},
		{"a\u202eb", ErrNameForbidden},
		{"a\u2066b", ErrNameForbidden},
		{"a\u2028b", ErrNameForbidden},
		{"a\ufeffb", ErrNameForbidden},
		{"\u200d", ErrNameInvisible},
	}
	for _, tc := range cases {
		t.Run(tc.want.Error()+" "+tc.in, func(t *testing.T) {
			_, err := Name(tc.in)
			if !errors.Is(err, tc.want) {
				t.Fatalf("got %v, want %v", err, tc.want)
			}
		})
	}
}

func TestPhoneNumber(t *testing.T) {
	valid := []struct{ in, want string }{
		{"+358 40 123-4567", "+358401234567"},
		{"00358401234567", "+358401234567"},
		{"(+1) 202.555.0100", "+12025550100"},
		{"+" + strings.Repeat("1", 15), "+" + strings.Repeat("1", 15)},
		{"\t+358401234567\n", "+358401234567"},
		{"+44 (0)20 7946 0958", "+442079460958"},
		{"+358 (0)40 123 4567", "+358401234567"},
		{"+358\t40123456", "+35840123456"},
	}
	for _, tc := range valid {
		t.Run("valid "+tc.in, func(t *testing.T) {
			got, err := PhoneNumber(tc.in)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got != tc.want {
				t.Errorf("got %q, want %q", got, tc.want)
			}
		})
	}

	invalid := []string{
		"040123456", "+0123", "+1", "+" + strings.Repeat("1", 16),
		"abc", "", "   ", "+00123", "(0)40 123",
	}
	for _, in := range invalid {
		t.Run("invalid "+in, func(t *testing.T) {
			_, err := PhoneNumber(in)
			if err == nil {
				t.Fatal("expected error, got nil")
			}
			if strings.TrimSpace(in) != "" && strings.Contains(err.Error(), in) {
				t.Errorf("error leaks input value: %q", err.Error())
			}
		})
	}
}
