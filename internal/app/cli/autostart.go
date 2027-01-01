package cli

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"github.com/DevWolk/garminctl/internal/ship/clix"
	"github.com/DevWolk/garminctl/internal/ship/hostexec"
	"github.com/DevWolk/garminctl/internal/ship/refusal"
)

// autostart manages a Startup shortcut for the hidden Windows server.
// Its binary copy in %LOCALAPPDATA%\garminctl does not depend on this checkout.
func (c *cli) autostart(ctx context.Context, line *clix.Line) error {
	words, err := line.Read(0, 1)
	if err != nil {
		return err
	}

	mode := "status"
	if len(words) > 0 {
		mode = words[0]
	}

	if !slices.Contains([]string{"on", "off", "status"}, mode) {
		return refusal.Invalidf("autostart is on, off or status, not %q", mode)
	}

	ps := hostexec.PowerShellPath()
	if ps == "" {
		return errors.New("autostart needs Windows (or WSL with powershell.exe reachable)")
	}

	var src string

	if mode == "on" {
		if src, err = autostartSource(ctx); err != nil {
			return err
		}
	}

	script := autostartScript(mode, src)

	//nolint:gosec // argv is fixed: ps is powershell.exe as found by PowerShellPath; the script is built from literals and a quoted path
	cmd := exec.CommandContext(ctx, ps, "-NoProfile", "-NonInteractive", "-Command", script)
	hostexec.HideConsole(cmd)
	out, err := cmd.CombinedOutput()
	c.out.Print(strings.TrimRight(string(out), "\r\n") + "\n")

	return err
}

// autostartSource is the Windows path of the CLI that "autostart on" copies.
func autostartSource(ctx context.Context) (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}

	if runtime.GOOS == "windows" {
		return exe, nil
	}

	// WSL: use the Windows build next to this binary.
	src := filepath.Join(filepath.Dir(exe), "garminctl.exe")
	if _, err := os.Stat(src); err != nil {
		return "", fmt.Errorf("no Windows build at %s (go build with GOOS=windows first)", src)
	}

	out, err := exec.CommandContext(ctx, "wslpath", "-w", src).Output() //nolint:gosec // argv is fixed; src is our own binary's path
	if err != nil {
		return "", fmt.Errorf("wslpath: %w", err)
	}

	return strings.TrimSpace(string(out)), nil
}

// autostartScript stops at the first failed step, so a copy that could not be
// replaced (for example while the server runs from it) fails the command
// instead of leaving a shortcut to the old copy.
func autostartScript(mode, src string) string {
	const prefix = `$ErrorActionPreference = 'Stop'; $lnk = Join-Path ([Environment]::GetFolderPath('Startup')) 'garminctl.lnk'; `

	switch mode {
	case "off":
		return prefix + `if (Test-Path $lnk) { Remove-Item $lnk; 'removed ' + $lnk } else { 'was off' }`
	case "on":
		// The command of the shortcut finds the copy through the variable: the name of
		// the user's folder may hold a quote, which would end a path written there.
		const shortcut = `-NoProfile -WindowStyle Hidden -Command "& (Join-Path $env:LOCALAPPDATA 'garminctl\garminctl.exe') serve"`

		return prefix + `$dir = Join-Path $env:LOCALAPPDATA 'garminctl'; New-Item -ItemType Directory -Force $dir | Out-Null; ` +
			`Copy-Item -Force ` + hostexec.PowerShellQuote(src) + ` (Join-Path $dir 'garminctl.exe'); ` +
			`$sh = New-Object -ComObject WScript.Shell; $s = $sh.CreateShortcut($lnk); $s.TargetPath = 'powershell.exe'; ` +
			`$s.Arguments = ` + hostexec.PowerShellQuote(shortcut) + `; ` +
			`$s.WorkingDirectory = $dir; $s.Description = 'garminctl: sync the Garmin watch in the background'; $s.Save(); ` +
			`'on: ' + $lnk + ' (web UI at http://127.0.0.1:8787 after the next sign-in)'`
	default:
		return prefix + `if (Test-Path $lnk) { 'on: ' + $lnk } else { 'off' }`
	}
}
