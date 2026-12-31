package refusal

import (
	"errors"
	"fmt"
	"testing"
)

func TestARefusalAddsOnlyItsKind(t *testing.T) {
	t.Parallel()

	cause := errors.New("cause")

	for kind, refuse := range map[Kind]func(string, ...any) error{Invalid: Invalidf, Missing: Missingf, Conflict: Conflictf, Unsupported: Unsupportedf, SignIn: SignInf} {
		err := fmt.Errorf("while reading: %w", refuse("%s: %w", "name", cause))
		if KindOf(err) != kind || err.Error() != "while reading: name: cause" || !errors.Is(err, cause) {
			t.Errorf("kind=%d error=%v", KindOf(err), err)
		}
	}

	if KindOf(cause) != 0 || KindOf(nil) != 0 {
		t.Error("an error without a kind has one")
	}
}
