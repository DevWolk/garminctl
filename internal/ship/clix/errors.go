package clix

import (
	"context"
	"errors"
	"flag"

	"github.com/DevWolk/garminctl/internal/ship/refusal"
)

// ExitCode maps the outcome of run to a Unix exit status: the end of the work first,
// then the kind of a refusal. A wrong value is a mistake in the command line, whoever
// finds it: the parser or a feature.
func ExitCode(err error) int {
	switch {
	case err == nil, errors.Is(err, flag.ErrHelp):
		return 0
	case errors.Is(err, context.Canceled):
		return 130
	case refusal.KindOf(err) == refusal.Invalid:
		return 2
	}

	return 1
}
