package fit

import (
	"os"
	"path/filepath"
	"testing"
)

// addFiles adds the files that match pattern to the inputs f starts from.
func addFiles(f *testing.F, pattern string) {
	f.Helper()

	files, err := filepath.Glob(pattern)
	if err != nil || len(files) == 0 {
		f.Fatalf("no files match %s: %v", pattern, err)
	}

	for _, file := range files {
		data, err := os.ReadFile(file)
		if err != nil {
			f.Fatal(err)
		}

		f.Add(data)
	}
}
