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
	ErrNameForbidden   = errors.New("name: character not allowed")
	ErrNumberTrunkZero = errors.New("number: (0) only allowed right after the country code")
	ErrNumberNotE164   = errors.New("number: not E.164")
)

var (
	e164Re = regexp.MustCompile(`^\+[1-9][0-9]{1,14}$`)
	// trunkZeroRe matches "+", a country code of 1-3 digits written together, and a
	// "(0)" right after it. Separators may sit around the code, and the "+" and code
	// may be in parentheses: "+44 (0)20", "+358(0)40", "(+44) (0)20", "+ 358 (0)40".
	trunkZeroRe = regexp.MustCompile(`^\(?\+[\s\v\x{85}\p{Z}\p{Pd}\x{2212}.]*([1-9][0-9]{0,2})\)?[\s\v\x{85}\p{Z}\p{Pd}\x{2212}.]*\([\s\v\x{85}\p{Z}]*0[\s\v\x{85}\p{Z}]*\)`)
)

// Name trims s, then checks it (D05): not empty, at most MaxNameLength characters,
// and only allowed characters (see notAllowedInName). It returns the trimmed name.
func Name(s string) (string, error) {
	s = strings.TrimSpace(s)
	switch {
	case s == "":
		return "", ErrNameEmpty
	case utf8.RuneCountInString(s) > MaxNameLength:
		return "", ErrNameTooLong
	case strings.ContainsFunc(s, notAllowedInName):
		return "", ErrNameForbidden
	}
	return s, nil
}

// notAllowedInName reports whether r may not appear in a name. Allowed (D05):
// printable ASCII, Latin letters (Lu/Ll) with or without precomposed accents, and
// the typographic apostrophe U+2019. Latin compatibility forms that imitate ASCII
// letters or punctuation are excluded. Invalid UTF-8 decodes to U+FFFD and is
// therefore rejected.
func notAllowedInName(r rune) bool {
	switch {
	case r >= 0x20 && r <= 0x7E, r == '\u2019':
		return false
	case r >= 0x2100 && r <= 0x214F, // letterlike symbols (Kelvin sign)
		r >= 0xFF00 && r <= 0xFFEF,                                                       // fullwidth forms
		r >= 0xFB00 && r <= 0xFB06,                                                       // ligatures (fi, fl, ff, ...)
		r == 0x0132, r == 0x0133, r >= 0x01C4 && r <= 0x01CC, r >= 0x01F1 && r <= 0x01F3, // digraphs (ij, lj, nj, dz)
		r == 0xA78B, r == 0xA78C, // saltillo, looks like '
		r >= 0x1D00 && r <= 0x1DBF, r >= 0x1DF00 && r <= 0x1DFFF, r == 0xA730, r == 0xA731, // small capitals, phonetic letters
		r == 0x0262, r == 0x026A, r == 0x0274, r == 0x0276, r == 0x0280, r == 0x0281,
		r == 0x028F, r == 0x0299, r == 0x029B, r == 0x029C, r == 0x029F: // IPA small capitals
		return true
	}
	return !unicode.Is(unicode.Latin, r) || !unicode.In(r, unicode.Lu, unicode.Ll)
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
