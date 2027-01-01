package hostexec

import (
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
