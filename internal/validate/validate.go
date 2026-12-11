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
	e164Re      = regexp.MustCompile(`^\+[1-9][0-9]{1,14}$`)
	trunkZeroRe = regexp.MustCompile(`^(\+[1-9][0-9]{0,2})\(0\)`)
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
	case strings.ContainsFunc(s, isForbiddenNameRune):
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

// isVisibleRune reports whether r is neither whitespace nor a format (Cf) character.
func isVisibleRune(r rune) bool {
	return !unicode.IsSpace(r) && !unicode.Is(unicode.Cf, r)
}

// PhoneNumber normalizes s to E.164 (D05): it removes whitespace, dashes and dots,
// turns a leading 00 into +, removes a (0) directly after the country code,
// rejects a (0) anywhere else, removes the remaining parentheses, and requires E.164.
func PhoneNumber(s string) (string, error) {
	s = strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) || unicode.Is(unicode.Pd, r) || r == '\u2212' || r == '.' {
			return -1
		}
		return r
	}, s)
	if strings.HasPrefix(s, "00") {
		s = "+" + s[2:]
	}
	s = trunkZeroRe.ReplaceAllString(s, "$1")
	if strings.Contains(s, "(0)") {
		return "", ErrNumberTrunkZero
	}
	s = strings.NewReplacer("(", "", ")", "").Replace(s)
	if !e164Re.MatchString(s) {
		return "", ErrNumberNotE164
	}
	return s, nil
}
