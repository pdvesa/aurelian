// Package validate holds the input rules shared by the domain packages (D05):
// names and phone numbers. Each function normalizes its input, checks it, and
// returns the normalized value or one of this package's sentinel errors.
// The errors never contain the input.
package validate

import (
	"errors"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

// MaxNameLength is the longest allowed name in characters (VARCHAR(255) in the migrations).
const MaxNameLength = 255

var (
	ErrNameEmpty       = errors.New("name: empty")
	ErrNameTooLong     = errors.New("name: too long")
	ErrNameControl     = errors.New("name: control character")
	ErrNameForbidden   = errors.New("name: forbidden character")
	ErrNameInvisible   = errors.New("name: nothing visible")
	ErrNumberTrunkZero = errors.New("number: (0) only allowed right after the country code")
	ErrNumberNotE164   = errors.New("number: not E.164")
)

var (
	e164Re = regexp.MustCompile(`^\+[1-9][0-9]{1,14}$`)
	// trunkZeroRe matches "+", a country code of 1-3 digits written together, and a
	// "(0)" right after it. Separators may sit around the code, and the "+" and code
	// may be in parentheses: "+44 (0)20", "+358(0)40", "(+44) (0)20", "+ 358 (0)40".
	trunkZeroRe = regexp.MustCompile(`^\(?\+[\s\p{Z}\p{Pd}\x{2212}.]*([1-9][0-9]{0,2})\)?[\s\p{Z}\p{Pd}\x{2212}.]*\([\s\p{Z}]*0[\s\p{Z}]*\)`)
)

// Name trims s, then checks it (D05). It returns the trimmed name.
func Name(s string) (string, error) {
	s = strings.TrimSpace(s)
	switch {
	case s == "":
		return "", ErrNameEmpty
	case utf8.RuneCountInString(s) > MaxNameLength:
		return "", ErrNameTooLong
	case strings.ContainsFunc(s, unicode.IsControl):
		return "", ErrNameControl
	case !utf8.ValidString(s), strings.ContainsFunc(s, isForbiddenNameRune), hasVariationSelectorRun(s):
		return "", ErrNameForbidden
	case !strings.ContainsFunc(s, isVisibleRune):
		return "", ErrNameInvisible
	}
	return s, nil
}

// isForbiddenNameRune reports whether r may not appear in a name: line and
// paragraph separators, bidi overrides, embeddings and isolates, invisible
// spacing, Hangul fillers and the Braille blank (they look like nothing), and
// tag characters (invisible ASCII copies that can hide text). Control characters
// are rejected separately. ZWNJ, ZWJ, LRM and RLM are allowed because real names
// and emoji use them.
func isForbiddenNameRune(r rune) bool {
	switch {
	case unicode.In(r, unicode.Zl, unicode.Zp):
		return true
	case r >= 0x202A && r <= 0x202E, r >= 0x2066 && r <= 0x2069:
		return true
	case r == 0x200B, r == 0x2060, r == 0xFEFF:
		return true
	case r == 0x115F, r == 0x1160, r == 0x3164, r == 0xFFA0, r == 0x2800:
		return true
	case r >= 0xE0000 && r <= 0xE007F:
		return true
	}
	return false
}

// isVisibleRune reports whether r renders as something: a letter, digit, punctuation
// mark or symbol that isn't default-ignorable. Combining marks, variation selectors,
// format characters and whitespace alone are not visible.
func isVisibleRune(r rune) bool {
	return unicode.In(r, unicode.L, unicode.N, unicode.P, unicode.S) &&
		!unicode.Is(unicode.Other_Default_Ignorable_Code_Point, r)
}

// hasVariationSelectorRun reports whether s has two variation selectors in a row.
// One after a character is normal (emoji, CJK variant forms); a run can hide data.
func hasVariationSelectorRun(s string) bool {
	prev := false
	for _, r := range s {
		vs := unicode.Is(unicode.Variation_Selector, r)
		if vs && prev {
			return true
		}
		prev = vs
	}
	return false
}

// PhoneNumber normalizes s to E.164 (D05): it removes format characters, turns a
// leading 00 into +, removes a (0) that directly follows the country code (any other
// (0) is rejected), removes whitespace, dashes, dots and the remaining parentheses,
// and requires E.164. The (0) rule runs before separators are removed, so the
// written country code marks where the national number starts.
func PhoneNumber(s string) (string, error) {
	s = strings.Map(dropFormat, s)
	s = strings.TrimSpace(s)
	if strings.HasPrefix(s, "00") {
		s = "+" + s[2:]
	}
	s = trunkZeroRe.ReplaceAllString(s, "+$1")
	s = strings.Map(dropSeparator, s)
	if strings.Contains(s, "(0)") {
		return "", ErrNumberTrunkZero
	}
	s = strings.NewReplacer("(", "", ")", "").Replace(s)
	if !e164Re.MatchString(s) {
		return "", ErrNumberNotE164
	}
	return s, nil
}

// dropFormat removes format characters (bidi marks, LRM, ZWSP, soft hyphen) for strings.Map.
func dropFormat(r rune) rune {
	if unicode.Is(unicode.Cf, r) {
		return -1
	}
	return r
}

// dropSeparator removes whitespace, dashes, the minus sign and dots for strings.Map.
func dropSeparator(r rune) rune {
	if unicode.IsSpace(r) || unicode.Is(unicode.Pd, r) || r == '\u2212' || r == '.' {
		return -1
	}
	return r
}
