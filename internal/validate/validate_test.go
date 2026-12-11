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

func TestName(t *testing.T) {
	long := strings.Repeat("a", 256)
	tests := []struct {
		in      string
		want    string // expected result when wantErr is nil
		wantErr error
	}{
		// valid
		{in: "\t  Bob\n", want: "Bob"},
		{in: "Ann-Marie O'Neil", want: "Ann-Marie O'Neil"},
		{in: "Jos\u00e9", want: "Jos\u00e9"},
		{in: "\u4e2d", want: "\u4e2d"},
		{in: strings.Repeat("\u00e4", 255), want: strings.Repeat("\u00e4", 255)},
		{in: "\u200dBob", want: "\u200dBob"},             // leading ZWJ
		{in: "a\u200cb", want: "a\u200cb"},               // ZWNJ
		{in: "a\u200eb\u200fc", want: "a\u200eb\u200fc"}, // LRM and RLM
		{in: "\u0645\u06cc\u200c\u062e\u0648\u0627\u0647\u0645", want: "\u0645\u06cc\u200c\u062e\u0648\u0627\u0647\u0645"}, // Persian with ZWNJ
		{in: "\u0928\u092e\u0938\u094d\u0924\u0947", want: "\u0928\u092e\u0938\u094d\u0924\u0947"},                         // Hindi
		{in: "\u0e2a\u0e27\u0e31\u0e2a\u0e14\u0e35", want: "\u0e2a\u0e27\u0e31\u0e2a\u0e14\u0e35"},                         // Thai
		{in: "\u2764\ufe0f", want: "\u2764\ufe0f"},                                                                         // heart + VS16
		{in: "1\ufe0f\u20e3", want: "1\ufe0f\u20e3"},                                                                       // keycap
		{in: "\U0001F468\u200d\U0001F469\u200d\U0001F467", want: "\U0001F468\u200d\U0001F469\u200d\U0001F467"},             // family emoji
		{in: "\u845b\U000E0100", want: "\u845b\U000E0100"},                                                                 // CJK + variation selector
		{in: "\U0001F3F4", want: "\U0001F3F4"},                                                                             // flag base without tags

		// empty
		{in: "", wantErr: ErrNameEmpty},
		{in: "   ", wantErr: ErrNameEmpty},
		{in: "\t\n", wantErr: ErrNameEmpty},

		// too long
		{in: strings.Repeat("\u00e4", 256), wantErr: ErrNameTooLong},
		{in: marker + long, wantErr: ErrNameTooLong},

		// control characters
		{in: marker + "\x00b", wantErr: ErrNameControl},
		{in: marker + "\tb", wantErr: ErrNameControl},
		{in: marker + "\nb", wantErr: ErrNameControl},

		// forbidden: invisible spacing, bidi controls, separators, BOM
		{in: "\u200b", wantErr: ErrNameForbidden},
		{in: marker + "\u200b", wantErr: ErrNameForbidden},
		{in: marker + "\u202e" + "b", wantErr: ErrNameForbidden}, // RLO
		{in: marker + "\u2066" + "b", wantErr: ErrNameForbidden}, // LRI
		{in: marker + "\u2028" + "b", wantErr: ErrNameForbidden}, // line separator
		{in: marker + "\ufeff" + "b", wantErr: ErrNameForbidden}, // BOM
		{in: marker + "\u2060" + "b", wantErr: ErrNameForbidden}, // word joiner
		// forbidden: Hangul fillers and Braille blank inside text
		{in: "a\u115fb", wantErr: ErrNameForbidden},
		{in: "a\u1160b", wantErr: ErrNameForbidden},
		{in: "a\u3164b", wantErr: ErrNameForbidden},
		{in: "a\uffa0b", wantErr: ErrNameForbidden},
		{in: "a\u2800b", wantErr: ErrNameForbidden},
		// forbidden: tag characters, range ends, England flag sequence
		{in: "\U000E0041", wantErr: ErrNameForbidden},
		{in: "a\U000E0000b", wantErr: ErrNameForbidden},
		{in: "a\U000E007Fb", wantErr: ErrNameForbidden},
		{in: "\U0001F3F4\U000E0067\U000E0062\U000E0065\U000E006E\U000E0067\U000E007F", wantErr: ErrNameForbidden},
		// forbidden: two variation selectors in a row, invalid UTF-8
		{in: "Alice\U000E0101\U000E0101", wantErr: ErrNameForbidden},
		{in: "a\ufe0f\ufe0fb", wantErr: ErrNameForbidden},
		{in: "\xff\xfe", wantErr: ErrNameForbidden},
		{in: "a\xffb", wantErr: ErrNameForbidden},

		// nothing visible
		{in: "\u200d", wantErr: ErrNameInvisible},       // ZWJ
		{in: "\u200d\u200c", wantErr: ErrNameInvisible}, // ZWJ + ZWNJ
		{in: "\u200e", wantErr: ErrNameInvisible},       // LRM
		{in: "\ufe0f", wantErr: ErrNameInvisible},       // variation selector
		{in: "\u034f", wantErr: ErrNameInvisible},       // combining grapheme joiner
		{in: "\u0301", wantErr: ErrNameInvisible},       // combining mark
		{in: "\u0301\u0301", wantErr: ErrNameInvisible}, // two combining marks
		{in: "\U000E0100", wantErr: ErrNameInvisible},   // variation selector supplement
		{in: "\u17b4", wantErr: ErrNameInvisible},       // Khmer inherent vowel
		{in: "\u180b", wantErr: ErrNameInvisible},       // Mongolian free variation selector
		{in: "\U000E0080", wantErr: ErrNameInvisible},   // unassigned default-ignorable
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
	const uk = "+442079460958"
	tests := []struct {
		in      string
		want    string // expected result when wantErr is nil
		wantErr error
	}{
		// valid: separators and prefixes
		{in: "+358 40 123-4567", want: fi},
		{in: "00358401234567", want: fi},
		{in: "(+1) 202.555.0100", want: "+12025550100"},
		{in: "+" + strings.Repeat("1", 15), want: "+" + strings.Repeat("1", 15)},
		{in: "\t+358401234567\n", want: fi},
		{in: "+358-40-123-4567", want: fi},
		// valid: whitespace variants between digit groups
		{in: "+358\u00a040\u00a0123\u00a04567", want: fi},
		{in: "+358\u202f40\u202f123\u202f4567", want: fi},
		{in: "+358\u200940\u2009123\u20094567", want: fi},
		{in: "+358\u300040\u3000123\u30004567", want: fi},
		{in: "+358\t40\t123\t4567", want: fi},
		{in: "+358\n40\n123\n4567", want: fi},
		// valid: dash variants between digit groups
		{in: "+358\u201040\u2010123\u20104567", want: fi},
		{in: "+358\u201140\u2011123\u20114567", want: fi},
		{in: "+358\u201240\u2012123\u20124567", want: fi},
		{in: "+358\u201340\u2013123\u20134567", want: fi},
		{in: "+358\u201440\u2014123\u20144567", want: fi},
		{in: "+358\u201540\u2015123\u20154567", want: fi},
		{in: "+358\u221240\u2212123\u22124567", want: fi},
		// valid: (0) right after the country code is removed
		{in: "+44 (0)20 7946 0958", want: uk},
		{in: "+358(0)40 123 4567", want: fi},
		{in: "+1 (0) 202 555 0100", want: "+12025550100"},
		{in: "00358 (0)40 123 4567", want: fi},
		{in: "(+44) (0)20 7946 0958", want: uk},
		{in: "00 358 (0)40 123 4567", want: fi},
		{in: "+ 358 (0)40 123 4567", want: fi},
		{in: "+44 ( 0 ) 20 7946 0958", want: uk},
		{in: "+44 (0)20 7946\u20130958", want: uk},
		{in: "+44 (0)(20) 7946 0958", want: uk},
		{in: "+441(0)23 4567", want: "+441234567"}, // documented ambiguity: 1-3 digit code, first 3 taken as code
		// valid: other parentheses are removed
		{in: "+1 (555) 123-4567", want: "+15551234567"},
		{in: "+44 (20) 7946 0958", want: uk},
		// valid: format characters are removed
		{in: "\u202a+358 40 123 4567\u202c", want: fi},
		{in: "\u200e+358 40 123 4567", want: fi},
		{in: "+358\u00ad40 123 4567", want: fi},
		{in: "+358\u2066401234567\u2069", want: fi},
		{in: "+358\u200b401234567", want: fi},

		// not E.164
		{in: "", wantErr: ErrNumberNotE164},
		{in: "   ", wantErr: ErrNumberNotE164},
		{in: "040123456", wantErr: ErrNumberNotE164},
		{in: "040 123 4567", wantErr: ErrNumberNotE164},
		{in: "+0123", wantErr: ErrNumberNotE164},
		{in: "+00123", wantErr: ErrNumberNotE164},
		{in: "+1", wantErr: ErrNumberNotE164},
		{in: "+" + strings.Repeat("1", 16), wantErr: ErrNumberNotE164},
		{in: "abc", wantErr: ErrNumberNotE164},
		{in: "+358abc4567", wantErr: ErrNumberNotE164},
		{in: "+\uff13\uff15\uff18\uff14\uff10\uff11\uff12\uff13\uff14\uff15\uff16\uff17", wantErr: ErrNumberNotE164}, // fullwidth digits

		// (0) not directly after the country code
		{in: "+358 40 123 (0) 4567", wantErr: ErrNumberTrunkZero},
		{in: "+(0)358401234567", wantErr: ErrNumberTrunkZero},
		{in: "+3584 (0)0 123 456", wantErr: ErrNumberTrunkZero},
		{in: "(0)40 123 4567", wantErr: ErrNumberTrunkZero},
		{in: "+358 (0)(0)40 123 4567", wantErr: ErrNumberTrunkZero},
		{in: "+44 1 (0) 23 4567", wantErr: ErrNumberTrunkZero},
		{in: "+1 23 (0) 4567890", wantErr: ErrNumberTrunkZero},
		{in: "+44((0))20 7946 0958", wantErr: ErrNumberTrunkZero},
		{in: "00(0)", wantErr: ErrNumberTrunkZero},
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
