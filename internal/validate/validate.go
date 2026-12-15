// Package validate holds the input rules shared by the domain packages (D05):
// names and phone numbers. Each function normalizes its input, checks it, and
// returns the normalized value or one of this package's sentinel errors.
// The errors never contain the input.
// Note: since error does not contain input it should be made to notify where/why it failed ie. not allowed letter
package validate

import (
	"errors"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	// MaxNameLength is the longest allowed name in characters (VARCHAR(255) in the migrations).
	MaxNameLength = 255
	// MaxNumberDigits is the most digits an E.164 number has, country code included.
	MaxNumberDigits = 15
	// MaxNumberLength is the longest normalized number: "+" and MaxNumberDigits
	// digits. It fits contacts.number VARCHAR(30) (migration 003).
	MaxNumberLength = 1 + MaxNumberDigits
	// maxNumberInputBytes caps the raw input before normalization, so huge inputs
	// aren't copied around. A real formatted number is far shorter.
	maxNumberInputBytes = 128
)

var (
	ErrNameEmpty     = errors.New("name: empty")
	ErrNameTooLong   = errors.New("name: too long")
	ErrNameForbidden = errors.New("name: character not allowed")
	ErrNumberNotE164 = errors.New("number: not E.164")
)

var (
	// nameRe is the D05 name allowlist: printable ASCII, the apostrophe U+2019 and
	// any Latin-script character. Digits and punctuation are in the ASCII range
	// because they aren't Latin script.
	nameRe = regexp.MustCompile(`^[\x20-\x7E\x{2019}\p{Latin}]+$`)
	// e164Re is the shape of a normalized number: "+", then at least two digits,
	// the first one 1-9. The length limit is checked against MaxNumberLength.
	e164Re = regexp.MustCompile(`^\+[1-9][0-9]+$`)
)

// Name trims s, then checks it (D05): not empty, at most MaxNameLength characters,
// and only allowed characters (see nameRe). It returns the trimmed name.
func Name(s string) (string, error) {
	s = strings.TrimSpace(s)
	switch {
	case s == "":
		return "", ErrNameEmpty
	case utf8.RuneCountInString(s) > MaxNameLength:
		return "", ErrNameTooLong
	case !nameRe.MatchString(s):
		return "", ErrNameForbidden
	}
	return s, nil
}

// PhoneNumber normalizes s to E.164 (D05). Only international notation is
// accepted: formatting is removed (see dropFormatting), a leading 00 becomes +,
// and the result must be E.164. Parentheses and national format are rejected.
// extra notes: some languages might break, same with some non european country prefixes
func PhoneNumber(s string) (string, error) {
	if len(s) > maxNumberInputBytes {
		return "", ErrNumberNotE164
	}
	s = strings.Map(dropFormatting, s)
	if strings.HasPrefix(s, "00") {
		s = "+" + s[2:]
	}
	if !e164Re.MatchString(s) || len(s) > MaxNumberLength {
		return "", ErrNumberNotE164
	}
	return s, nil
}

// dropFormatting removes format characters (bidi marks, LRM, ZWSP, soft hyphen),
// whitespace, dashes, the minus sign U+2212 and dots, for strings.Map.
func dropFormatting(r rune) rune {
	if unicode.Is(unicode.Cf, r) || unicode.IsSpace(r) || unicode.Is(unicode.Pd, r) || r == '\u2212' || r == '.' {
		return -1
	}
	return r
}
