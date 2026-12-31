//go:build unix

package application

import (
	"os"
	"testing"
)

func TestEveryoneMayStartTheNewProgram(t *testing.T) {
	t.Parallel()

	file := program(t)
	if err := os.Chmod(file, 0o700); err != nil {
		t.Fatal(err)
	}

	if err := replaceProgram(file, file+".previous", []byte("new program")); err != nil {
		t.Fatal(err)
	}

	info, err := os.Stat(file)
	if err != nil || info.Mode().Perm() != 0o755 {
		t.Fatalf("mode = %v, %v", info.Mode(), err)
	}
}
