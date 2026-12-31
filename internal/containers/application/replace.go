package application

import (
	"errors"
	"os"
	"path/filepath"

	"github.com/DevWolk/garminctl/internal/ship/hostfile"
)

// replaceProgram puts program in the place of file and keeps the old one as
// previous. At every moment one of the two is at file, also when it stops midway.
func replaceProgram(file, previous string, program []byte) (err error) {
	next, err := os.CreateTemp(filepath.Dir(file), filepath.Base(file)+".new-*")
	if err != nil {
		return err
	}

	defer func() {
		if err != nil {
			_ = next.Close()
			err = errors.Join(err, os.Remove(next.Name()))
		}
	}()

	if _, err := next.Write(program); err != nil {
		return err
	}

	if err := errors.Join(next.Chmod(0o755), next.Sync(), next.Close()); err != nil {
		return err
	}

	if err := keep(file, previous); err != nil {
		return err
	}

	return hostfile.Replace(next.Name(), file)
}

// keep makes previous a second name of file. An older previous goes only when the
// new one is there.
func keep(file, previous string) error {
	link := previous + ".new"
	_ = os.Remove(link) // Link reports one that stays

	if err := os.Link(file, link); err != nil {
		return err
	}
	defer func() { _ = os.Remove(link) }() // a rename between two names of one file does nothing

	return hostfile.Replace(link, previous)
}
