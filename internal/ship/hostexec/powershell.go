package hostexec

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"
)

// PowerShellPath returns the path of powershell.exe, or "" when unavailable.
func PowerShellPath() string {
	if runtime.GOOS == "windows" {
		if p, err := exec.LookPath("powershell.exe"); err == nil {
			return p
		}

		return ""
	}

	candidates := []string{
		"/mnt/c/Windows/System32/WindowsPowerShell/v1.0/powershell.exe",
		"/mnt/c/Windows/Sysnative/WindowsPowerShell/v1.0/powershell.exe",
	}
	for _, c := range candidates {
		if _, err := os.Stat(c); err == nil {
			return c
		}
	}

	return ""
}

// psQuotes doubles every character PowerShell treats as a single quote:
// ASCII ' and U+2018, U+2019, U+201A, U+201B.
var psQuotes = strings.NewReplacer("'", "''", "\u2018", "\u2018\u2018", "\u2019", "\u2019\u2019", "\u201a", "\u201a\u201a", "\u201b", "\u201b\u201b")

// PowerShellQuote writes s as a string of a PowerShell script.
func PowerShellQuote(s string) string { return "'" + psQuotes.Replace(s) + "'" }

// PowerShell is a hidden run of ps, the program PowerShellPath found, without the
// person's profile and without questions. A script in args quotes what it did not write
// itself with PowerShellQuote.
func PowerShell(ctx context.Context, ps string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, ps, append([]string{"-NoProfile", "-NonInteractive"}, args...)...) //nolint:gosec // see the comment: a fixed program, and the callers quote
	HideConsole(cmd)

	return cmd
}

// WindowsPath is how a Windows program finds path: WSL translates it, and on Windows it
// stays as it is.
func WindowsPath(ctx context.Context, path string) (string, error) {
	if runtime.GOOS == "windows" {
		return path, nil
	}

	out, err := exec.CommandContext(ctx, "wslpath", "-w", path).Output() //nolint:gosec // a fixed program, and no shell reads the path
	if err != nil {
		return "", fmt.Errorf("wslpath: %w", err)
	}

	return strings.TrimSpace(string(out)), nil
}
