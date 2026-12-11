package contact

import (
	"errors"
	"strings"
	"testing"
)

func TestValidateContactNumberError(t *testing.T) {
	_, _, err := validateContact("Bob", "040123456")
	if !errors.Is(err, ErrInvalidRequest) {
		t.Fatalf("got %v, want ErrInvalidRequest", err)
	}
	if strings.Contains(err.Error(), "040123456") {
		t.Errorf("error leaks input value: %q", err.Error())
	}
}
