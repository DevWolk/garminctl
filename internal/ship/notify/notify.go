// Package notify shows a desktop notification on Windows, also from WSL.
package notify

import (
	"context"
	"fmt"

	"github.com/DevWolk/garminctl/internal/ship/hostexec"
)

// Send shows a balloon notification through PowerShell and waits for its child.
// The caller owns its worker. Ending ctx removes the balloon and joins the child;
// where PowerShell is unavailable, Send returns immediately.
func Send(ctx context.Context, title, text string) {
	ps := hostexec.PowerShellPath()
	if ps == "" {
		return
	}

	script := fmt.Sprintf("Add-Type -AssemblyName System.Windows.Forms; Add-Type -AssemblyName System.Drawing; "+
		"$n = New-Object System.Windows.Forms.NotifyIcon; $n.Icon = [System.Drawing.SystemIcons]::Information; $n.Visible = $true; "+
		"$n.ShowBalloonTip(8000, %s, %s, [System.Windows.Forms.ToolTipIcon]::Info); Start-Sleep -Seconds 9; $n.Dispose()",
		hostexec.PowerShellQuote(title), hostexec.PowerShellQuote(text))

	// A notification that fails does not fail the finished sync.
	_ = hostexec.PowerShell(ctx, ps, "-WindowStyle", "Hidden", "-Command", script).Run()
}
