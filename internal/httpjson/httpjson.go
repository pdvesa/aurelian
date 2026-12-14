// Package httpjson decodes JSON request bodies with the strict rules of D05.
package httpjson

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
)

var (
	// errTrailingJSON means the body had another complete JSON value after the first one.
	errTrailingJSON = errors.New("unexpected trailing JSON")
	// errTrailingData means the body had data after the first JSON value that isn't valid JSON.
	errTrailingData = errors.New("unexpected trailing data")
)

// Decode decodes a single JSON value of type T from r's body, rejecting unknown
// fields and trailing data. On error it returns the zero value of T.
func Decode[T any](r *http.Request) (T, error) {
	var zero, v T
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&v); err != nil {
		return zero, fmt.Errorf("decode: %w", err)
	}
	err := dec.Decode(&struct{}{})
	if errors.Is(err, io.EOF) {
		return v, nil
	}
	if err == nil {
		return zero, errTrailingJSON
	}
	return zero, fmt.Errorf("%w: %w", errTrailingData, err)
}
