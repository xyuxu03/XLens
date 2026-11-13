// Package contract holds the shared vocabulary of the service layer: the
// validation/not-found/conflict error helpers, the pagination envelope, the
// store interfaces the aggregate composes, and the worker emit factory.
//
// It is a LEAF package — it imports only domain and scanner-model packages, never
// a sibling service package. Every service subpackage imports contract to reach
// this vocabulary; that is what keeps the dependency graph acyclic after the
// service package is split by domain.
package contract

import (
	"errors"
	"fmt"

	"github.com/xyuxu/xlens/internal/scanner/model"
)

// ValidationError marks request-level validation failures (HTTP 400/422).
type ValidationError struct{ Msg string }

func (e *ValidationError) Error() string { return e.Msg }

// Invalid builds a request validation error.
func Invalid(msg string) error { return &ValidationError{Msg: msg} }

// IsValidation reports whether err is a request validation error.
func IsValidation(err error) bool {
	var ve *ValidationError
	return errors.As(err, &ve)
}

// Conflict wraps model.ErrConflict so the REST layer maps it to 409.
func Conflict(msg string) error { return fmt.Errorf("%w: %s", model.ErrConflict, msg) }

// NotFound wraps model.ErrNotFound so the REST layer maps it to 404.
func NotFound(msg string) error { return fmt.Errorf("%w: %s", model.ErrNotFound, msg) }

// MapNotFound converts a store not-found into a service not-found error.
func MapNotFound(err error, kind string) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, model.ErrNotFound) {
		return NotFound(kind + " not found")
	}
	return err
}
