package validate

import (
	"errors"
	"fmt"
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
		{"ZWJ inside text", "a\u200db", "a\u200db"},
		{"ZWNJ inside text", "a\u200cb", "a\u200cb"},
		{"flag emoji without tags", "\U0001F3F4", "\U0001F3F4"},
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
		{"\t\n", ErrNameEmpty},
		{"", ErrNameEmpty},
		{strings.Repeat("a", 256), ErrNameTooLong},
		{"a\x00b", ErrNameControl},
		{"a\tb", ErrNameControl},
		{"\u200d\u200c", ErrNameInvisible},
		{"\u200e", ErrNameInvisible},
		// Hangul fillers and Braille blank, alone and inside visible text.
		{"\u115f", ErrNameForbidden},
		{"a\u115fb", ErrNameForbidden},
		{"\u1160", ErrNameForbidden},
		{"a\u1160b", ErrNameForbidden},
		{"\u3164", ErrNameForbidden},
		{"a\u3164b", ErrNameForbidden},
		{"\uffa0", ErrNameForbidden},
		{"a\uffa0b", ErrNameForbidden},
		{"\u2800", ErrNameForbidden},
		{"a\u2800b", ErrNameForbidden},
		// Tag characters: alone, after text, range ends, England flag sequence.
		{"\U000E0041", ErrNameForbidden},
		{"a\U000E0041", ErrNameForbidden},
		{"\U000E0000", ErrNameForbidden},
		{"a\U000E0000b", ErrNameForbidden},
		{"\U000E007F", ErrNameForbidden},
		{"a\U000E007Fb", ErrNameForbidden},
		{"\U0001F3F4\U000E0067\U000E0062\U000E0065\U000E006E\U000E0067\U000E007F", ErrNameForbidden},
	}
	for _, tc := range cases {
		t.Run(fmt.Sprintf("%v %q", tc.want, tc.in), func(t *testing.T) {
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
		// whitespace variants between digit groups
		{"+358\u00a040\u00a0123\u00a04567", "+358401234567"},
		{"+358\u202f40\u202f123\u202f4567", "+358401234567"},
		{"+358\u200940\u2009123\u20094567", "+358401234567"},
		{"+358\u300040\u3000123\u30004567", "+358401234567"},
		{"+358\t40\t123\t4567", "+358401234567"},
		{"+358\n40\n123\n4567", "+358401234567"},
		{"+358 40 123 4567", "+358401234567"},
		// dash variants between digit groups
		{"+358\u201040\u2010123\u20104567", "+358401234567"},
		{"+358\u201140\u2011123\u20114567", "+358401234567"},
		{"+358\u201240\u2012123\u20124567", "+358401234567"},
		{"+358\u201340\u2013123\u20134567", "+358401234567"},
		{"+358\u201440\u2014123\u20144567", "+358401234567"},
		{"+358\u201540\u2015123\u20154567", "+358401234567"},
		{"+358\u221240\u2212123\u22124567", "+358401234567"},
		{"+358-40-123-4567", "+358401234567"},
		// (0) rule, accepted
		{"+358(0)40 123 4567", "+358401234567"},
		{"+1 (0) 202 555 0100", "+12025550100"},
		{"00358 (0)40 123 4567", "+358401234567"},
		// other parentheses are removed
		{"+1 (555) 123-4567", "+15551234567"},
		{"+44 (20) 7946 0958", "+442079460958"},
		{"+1 (800) 555 0100", "+18005550100"},
	}
	for _, tc := range valid {
		t.Run(fmt.Sprintf("valid %q", tc.in), func(t *testing.T) {
			got, err := PhoneNumber(tc.in)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got != tc.want {
				t.Errorf("got %q, want %q", got, tc.want)
			}
			again, err := PhoneNumber(got)
			if err != nil {
				t.Fatalf("second pass: unexpected error: %v", err)
			}
			if again != got {
				t.Errorf("not idempotent: %q -> %q", got, again)
			}
		})
	}

	invalid := []struct {
		in   string
		want error
	}{
		{"040123456", ErrNumberNotE164},
		{"040 123 4567", ErrNumberNotE164},
		{"+0123", ErrNumberNotE164},
		{"+0123456789", ErrNumberNotE164},
		{"+1", ErrNumberNotE164},
		{"+" + strings.Repeat("1", 16), ErrNumberNotE164},
		{"abc", ErrNumberNotE164},
		{"+358abc4567", ErrNumberNotE164},
		{"", ErrNumberNotE164},
		{"   ", ErrNumberNotE164},
		{"+00123", ErrNumberNotE164},
		{"+358\u200b401234567", ErrNumberNotE164},
		{"+\uff13\uff15\uff18\uff14\uff10\uff11\uff12\uff13\uff14\uff15\uff16\uff17", ErrNumberNotE164},
		{"+358 40 123 (0) 4567", ErrNumberTrunkZero},
		{"+(0)358401234567", ErrNumberTrunkZero},
		{"+3584 (0)0 123 456", ErrNumberTrunkZero},
		{"(0)40 123 4567", ErrNumberTrunkZero},
		{"+358 (0)(0)40 123 4567", ErrNumberTrunkZero},
	}
	for _, tc := range invalid {
		t.Run(fmt.Sprintf("invalid %q", tc.in), func(t *testing.T) {
			_, err := PhoneNumber(tc.in)
			if !errors.Is(err, tc.want) {
				t.Fatalf("got %v, want %v", err, tc.want)
			}
			if strings.TrimSpace(tc.in) != "" && strings.Contains(err.Error(), tc.in) {
				t.Errorf("error leaks input value: %q", err.Error())
			}
		})
	}
}
