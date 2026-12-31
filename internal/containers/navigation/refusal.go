package navigation

import "errors"

// Reason says why navigation refuses a request.
type Reason int

// Reasons of a refusal.
const (
	BadFile     Reason = iota + 1 // the GPX file cannot be used
	Unsupported                   // the watch declares no input for such a file
	Conflict                      // the folder on the watch is not as the request needs it
)

// RefusalError is an error that is no failure: navigation wrote and deleted nothing.
type RefusalError struct {
	Reason Reason
	err    error
}

func (r *RefusalError) Error() string { return r.err.Error() }

// Unwrap returns the cause.
func (r *RefusalError) Unwrap() error { return r.err }

// ErrNoGPXInput reports a watch that declares no GPX input.
var ErrNoGPXInput = &RefusalError{Unsupported, errors.New("this watch declares no GPX input (GPSData); it cannot take GPX files over USB")}

// ErrNoCourseInput reports a watch that declares no input for course files.
var ErrNoCourseInput = &RefusalError{Unsupported, errors.New("this watch takes no courses over USB: it declares no input for course files (FIT_TYPE_6); if it takes saved locations, send the waypoints of the GPX file as places instead")}

// ErrNoPlacesInput reports a watch that declares no input for saved locations.
var ErrNoPlacesInput = &RefusalError{Unsupported, errors.New("this watch takes no saved locations over USB: it declares no input for them (FIT_TYPE_8)")}
