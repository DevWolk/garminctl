// Package refusal names why a request was refused, so that each interface can turn
// the reason into its own answer in one place. An error without a kind means that the
// work failed although nothing was wrong with the request.
package refusal

import (
	"errors"
	"fmt"
)

// Kind is what stands in the way of a request.
type Kind uint8

// The kinds. A name inside a change or a filter that nothing has is Invalid;
// Missing is for what the request itself is about.
const (
	Invalid     Kind = iota + 1 // a value of the request is wrong
	Missing                     // the app, file or record it asks for does not exist
	Conflict                    // something else must happen first
	Unsupported                 // this watch, file or account cannot do it
	SignIn                      // Garmin Connect does not know the user
)

type kindError struct {
	kind Kind
	err  error
}

func (e *kindError) Error() string { return e.err.Error() }

func (e *kindError) Unwrap() error { return e.err }

// Invalidf is fmt.Errorf for a wrong value.
func Invalidf(format string, args ...any) error {
	return &kindError{kind: Invalid, err: fmt.Errorf(format, args...)}
}

// Missingf is fmt.Errorf for something that does not exist.
func Missingf(format string, args ...any) error {
	return &kindError{kind: Missing, err: fmt.Errorf(format, args...)}
}

// Conflictf is fmt.Errorf for work that something else is in the way of.
func Conflictf(format string, args ...any) error {
	return &kindError{kind: Conflict, err: fmt.Errorf(format, args...)}
}

// Unsupportedf is fmt.Errorf for what this watch, file or account cannot do.
func Unsupportedf(format string, args ...any) error {
	return &kindError{kind: Unsupported, err: fmt.Errorf(format, args...)}
}

// SignInf is fmt.Errorf for a missing or refused sign-in.
func SignInf(format string, args ...any) error {
	return &kindError{kind: SignIn, err: fmt.Errorf(format, args...)}
}

// KindOf returns the kind of err, zero for none. The outermost refusal decides.
func KindOf(err error) Kind {
	if refused, ok := errors.AsType[*kindError](err); ok {
		return refused.kind
	}

	return 0
}
