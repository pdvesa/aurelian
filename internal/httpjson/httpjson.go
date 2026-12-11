// Package httpjson decodes JSON request bodies with the strict rules of D05.
package httpjson

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
)

// errTrailingData means the body had more data after the first JSON value.
var errTrailingData = errors.New("unexpected trailing data")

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
		return zero, errTrailingData
	}
	return zero, fmt.Errorf("%w: %w", errTrailingData, err)
}
