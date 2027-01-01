//go:build desktop

package desktop

import "context"

// windowHost is what the page can ask of the native window: its methods concern the
// window and its dialogs, never the watch or a job.
type windowHost interface {
	Emit(string)
	// Reveal shows the main window if it is not on screen.
	Reveal()
	Quit()
	OpenExternal(string) error
	SaveFile(context.Context, string) (string, error)
	// ConfirmReplace asks before an existing file chosen in SaveFile is replaced,
	// unless the native Save dialog already did.
	ConfirmReplace(context.Context, string) (bool, error)
}
