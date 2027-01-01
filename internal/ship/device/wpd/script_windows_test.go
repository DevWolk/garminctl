package wpd

import (
	"context"
	"testing"
	"time"

	"github.com/DevWolk/garminctl/internal/ship/hostexec"
)

// TestTheScriptGivesTheReasonOfAFailure runs the script itself: PowerShell has to compile
// it, and an answer must not hold PowerShell's own words. No watch is open, so the request
// fails; the text is that of an English Windows, as in CI.
func TestTheScriptGivesTheReasonOfAFailure(t *testing.T) {
	t.Setenv("LOCALAPPDATA", t.TempDir()) // the script is written there

	// Add-Type starts the C# compiler, which takes far longer on a loaded runner.
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()

	script, err := scriptPath(ctx)
	if err != nil {
		t.Fatal(err)
	}

	b, err := startReady(ctx, scriptCommand(ctx, hostexec.PowerShellPath(), script))
	if err != nil {
		t.Fatal(err)
	}

	defer func() {
		if err := b.Close(); err != nil {
			t.Error(err)
		}
	}()

	_, err = b.call(ctx, pathReq("read", "GARMIN/test.txt"))
	if want := "read GARMIN/test.txt: Object reference not set to an instance of an object."; err == nil || err.Error() != want {
		t.Fatalf("read without a watch = %v", err)
	}
}
