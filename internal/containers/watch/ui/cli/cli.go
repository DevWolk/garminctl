// Package cli offers the watch operations on the command line.
package cli

import (
	"github.com/DevWolk/garminctl/internal/containers/watch"
	"github.com/DevWolk/garminctl/internal/ship/clix"
	"github.com/DevWolk/garminctl/internal/ship/watchsession"
)

// Commands has a method for every command of the table.
type Commands struct {
	clix.Output

	Manager *watchsession.Manager
	Actions watch.Actions
}

// Table lists the commands.
func Table() []clix.Command[*Commands] {
	return []clix.Command[*Commands]{
		{Name: "devices", Help: "list connected devices", Run: (*Commands).devices},
		{Name: "info", Help: "show the connected watch", Run: (*Commands).info},
		{Name: "ls", Args: "[PATH]", Help: "list a directory on the watch", Run: (*Commands).list},
		{Name: "cat", Args: "[-o FILE] PATH", Help: "read a file (prints text or writes to FILE)", Run: (*Commands).cat},
		{Name: "put", Args: "FILE PATH", Help: "write a local file to the watch", Run: (*Commands).put},
		{Name: "rm", Args: "PATH", Help: "delete a file on the watch", Run: (*Commands).remove},
		{Name: "mkdir", Args: "PATH", Help: "create a folder on the watch", Run: (*Commands).mkdir},
		{Name: "decode", Args: "PATH", Help: "decode any FIT file on the watch", Run: (*Commands).decode},
		{Name: "backup", Args: "[-skip FOLDERS] DIR", Help: "copy the watch's storage to a folder", Run: (*Commands).backup},
		{Name: "hidden", Args: "[-write-test] PATH", Help: "list hidden files through the Windows MTP bridge", Run: (*Commands).hidden},
		{Name: "mtp", Args: "OPCODE [PARAM...]", Help: "read a raw PTP operation through the Windows MTP bridge", Run: (*Commands).mtp},
	}
}
