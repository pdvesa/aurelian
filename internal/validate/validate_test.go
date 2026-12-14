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
		{in: "Jos\u00e9", want: "Jos\u00e9"}, // precomposed
		{in: strings.Repeat("\u00e4", 255), want: strings.Repeat("\u00e4", 255)},
		// valid: allowlist boundaries
		{in: "~", want: "~"}, // U+007E, last printable ASCII
		{in: "a ~!@#$%^&*()_+{}|:<>?b", want: "a ~!@#$%^&*()_+{}|:<>?b"},
		{in: "O\u2019Neil", want: "O\u2019Neil"},
		{in: "Stra\u00dfe", want: "Stra\u00dfe"},
		{in: "\u00f8\u00e6\u0142\u0151", want: "\u00f8\u00e6\u0142\u0151"},
		{in: "Nguy\u1ec5n V\u0103n \u0110\u1ea1t", want: "Nguy\u1ec5n V\u0103n \u0110\u1ea1t"}, // Vietnamese
		{in: "J\u00e4\u00e4karhu_\u00f6\u00e5", want: "J\u00e4\u00e4karhu_\u00f6\u00e5"},
		// valid: trimming (TrimSpace also trims NBSP)
		{in: " Bob ", want: "Bob"},
		{in: "\u00a0Bob\u00a0", want: "Bob"},

		// valid: digits, IPA block, neighbours of excluded ranges
		{in: "Team 2 0123456789", want: "Team 2 0123456789"},
		{in: "Stra\u00dfe \u1e9e", want: "Stra\u00dfe \u1e9e"}, // capital sharp s
		{in: "\u0259li", want: "\u0259li"},                     // schwa
		{in: "\u0254\u025b", want: "\u0254\u025b"},             // open o, open e
		{in: "Ljubica", want: "Ljubica"},                       // digraph typed as two letters
		{in: "\u0131", want: "\u0131"},                         // just before U+0132
		{in: "\u0134", want: "\u0134"},                         // just after U+0133
		{in: "\u01cd", want: "\u01cd"},                         // just after U+01CC
		{in: "\u01f0", want: "\u01f0"},                         // just before U+01F1
		{in: "\u01f4", want: "\u01f4"},                         // just after U+01F3
		{in: "\u0263", want: "\u0263"},                         // just after U+0262
		{in: "\u0275", want: "\u0275"},                         // just after U+0274

		// empty
		{in: "", wantErr: ErrNameEmpty},
		{in: "   ", wantErr: ErrNameEmpty},
		{in: "\t\n", wantErr: ErrNameEmpty},

		// too long
		{in: strings.Repeat("\u00e4", 256), wantErr: ErrNameTooLong},
		{in: marker + long, wantErr: ErrNameTooLong},

		// forbidden: one row per class
		{in: marker + "\x00b", wantErr: ErrNameForbidden},                                   // NUL inside
		{in: marker + "\tb", wantErr: ErrNameForbidden},                                     // tab inside
		{in: marker + "\nb", wantErr: ErrNameForbidden},                                     // newline inside
		{in: marker + "\u200b", wantErr: ErrNameForbidden},                                  // ZWSP (format char)
		{in: marker + "\u202e" + "b", wantErr: ErrNameForbidden},                            // RLO (bidi control)
		{in: "a\ufe0fb", wantErr: ErrNameForbidden},                                         // variation selector
		{in: "\u0301", wantErr: ErrNameForbidden},                                           // combining mark alone
		{in: "\U000E0041", wantErr: ErrNameForbidden},                                       // tag character
		{in: "a\u3164b", wantErr: ErrNameForbidden},                                         // Hangul filler
		{in: "\U0001F600", wantErr: ErrNameForbidden},                                       // emoji
		{in: "\u01c5ivko", want: "\u01c5ivko"},                                              // titlecase digraph
		{in: "\u4e2d", wantErr: ErrNameForbidden},                                           // CJK
		{in: "\u0645\u06cc\u200c\u062e\u0648\u0627\u0647\u0645", wantErr: ErrNameForbidden}, // Persian
		{in: "a\xffb", wantErr: ErrNameForbidden},                                           // invalid UTF-8
		// forbidden: allowlist boundaries
		{in: "a\u007fb", wantErr: ErrNameForbidden},                 // DEL
		{in: "\u2018x", wantErr: ErrNameForbidden},                  // left single quote (only U+2019 allowed)
		{in: "\u212a", want: "\u212a"},                              // Kelvin sign
		{in: "\u212b", want: "\u212b"},                              // Angstrom sign
		{in: "\uff21lice", want: "\uff21lice"},                      // fullwidth A
		{in: "\u0410lice", wantErr: ErrNameForbidden},               // Cyrillic A homoglyph
		{in: "\u0391lice", wantErr: ErrNameForbidden},               // Greek Alpha homoglyph
		{in: "\u0418\u0432\u0430\u043d", wantErr: ErrNameForbidden}, // Cyrillic name
		{in: "Jose\u0301", wantErr: ErrNameForbidden},               // combining accent
		{in: "a\u00a0b", wantErr: ErrNameForbidden},                 // NBSP inside
		{in: "\u00aa", want: "\u00aa"},                              // Latin but Lo
		{in: "a\u02b0b", want: "a\u02b0b"},                          // Latin modifier letter (Lm)
		{in: "a\u0080b", wantErr: ErrNameForbidden},                 // C1 control
		// forbidden: Latin compatibility lookalikes, range ends and singles
		{in: "So\ufb01a", want: "So\ufb01a"},
		{in: "\ufb00", want: "\ufb00"},
		{in: "\ufb06", want: "\ufb06"},
		{in: "\u0132", want: "\u0132"},
		{in: "\u0133", want: "\u0133"},
		{in: "\u01c4", want: "\u01c4"},
		{in: "\u01cc", want: "\u01cc"},
		{in: "\u01f1", want: "\u01f1"},
		{in: "\u01f3", want: "\u01f3"},
		{in: "O\ua78bNeil", want: "O\ua78bNeil"},
		{in: "O\ua78cNeil", want: "O\ua78cNeil"},
		{in: "\u1d00", want: "\u1d00"},
		{in: "\u1dbf", wantErr: ErrNameForbidden},
		{in: "\U0001DF00", want: "\U0001DF00"},
		{in: "\U0001DFFF", wantErr: ErrNameForbidden},
		{in: "\ua730", want: "\ua730"},
		{in: "\ua731", want: "\ua731"},
		{in: "\u0299\u026a\u029f\u029f\u028f", want: "\u0299\u026a\u029f\u029f\u028f"}, // IPA small capitals spelling a word
		{in: "a\u0262b", want: "a\u0262b"},
		{in: "a\u026ab", want: "a\u026ab"},
		{in: "a\u028fb", want: "a\u028fb"},
		{in: "a\u0299b", want: "a\u0299b"},
		{in: "a\u029fb", want: "a\u029fb"},
		{in: "a\u0274b", want: "a\u0274b"},
		{in: "a\u0276b", want: "a\u0276b"},
		{in: "a\u0280b", want: "a\u0280b"},
		{in: "a\u0281b", want: "a\u0281b"},
		{in: "a\u029bb", want: "a\u029bb"},
		{in: "a\u029cb", want: "a\u029cb"},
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
		{in: "(+1) 202.555.0100", wantErr: ErrNumberNotE164},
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
		{in: "+44 (0)20 7946 0958", wantErr: ErrNumberNotE164},
		{in: "+358(0)40 123 4567", wantErr: ErrNumberNotE164},
		{in: "+1 (0) 202 555 0100", wantErr: ErrNumberNotE164},
		{in: "00358 (0)40 123 4567", wantErr: ErrNumberNotE164},
		{in: "(+44) (0)20 7946 0958", wantErr: ErrNumberNotE164},
		{in: "00 358 (0)40 123 4567", wantErr: ErrNumberNotE164},
		{in: "+ 358 (0)40 123 4567", wantErr: ErrNumberNotE164},
		{in: "+44 ( 0 ) 20 7946 0958", wantErr: ErrNumberNotE164},
		{in: "+44 (0)20 7946\u20130958", wantErr: ErrNumberNotE164},
		{in: "+44 (0)(20) 7946 0958", wantErr: ErrNumberNotE164},
		{in: "+441(0)23 4567", wantErr: ErrNumberNotE164}, // documented ambiguity: 1-3 digit code, first 3 taken as code
		// valid: other parentheses are removed
		{in: "+1 (555) 123-4567", wantErr: ErrNumberNotE164},
		{in: "+44 (20) 7946 0958", wantErr: ErrNumberNotE164},
		// valid: format characters are removed
		{in: "\u202a+358 40 123 4567\u202c", want: fi},
		{in: "\u200e+358 40 123 4567", want: fi},
		{in: "+358\u00ad40 123 4567", want: fi},
		{in: "+358\u2066401234567\u2069", want: fi},
		{in: "+358\u200b401234567", want: fi},
		// valid: step order (trim, format removal, 00 prefix, (0) rule)
		{in: " 00358 40 123 4567", want: fi},                          // trim before the 00 check
		{in: "\u200e00358 (0)40 123 4567", wantErr: ErrNumberNotE164}, // format chars removed before the 00 check
		{in: "+44 \u200e(0)20 7946 0958", wantErr: ErrNumberNotE164},  // format chars removed before the (0) rule
		{in: "+44-(0)-20 7946 0958", wantErr: ErrNumberNotE164},       // dash around the (0)
		{in: "+44.(0).20 7946 0958", wantErr: ErrNumberNotE164},       // dot around the (0)
		{in: "+44\v(0)20 7946 0958", wantErr: ErrNumberNotE164},       // vertical tab around the (0)
		{in: "+44\u0085(0)20 7946 0958", wantErr: ErrNumberNotE164},   // NEL around the (0)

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
		{in: "+358 40 123 (0) 4567", wantErr: ErrNumberNotE164},
		{in: "+(0)358401234567", wantErr: ErrNumberNotE164},
		{in: "+3584 (0)0 123 456", wantErr: ErrNumberNotE164},
		{in: "(0)40 123 4567", wantErr: ErrNumberNotE164},
		{in: "+358 (0)(0)40 123 4567", wantErr: ErrNumberNotE164},
		{in: "+44 1 (0) 23 4567", wantErr: ErrNumberNotE164},
		{in: "+1 23 (0) 4567890", wantErr: ErrNumberNotE164},
		{in: "+44((0))20 7946 0958", wantErr: ErrNumberNotE164},
		{in: "00(0)", wantErr: ErrNumberNotE164},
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
