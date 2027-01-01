// Package hostfile provides private host-file permissions and replacement.
// It owns no application data format and no account.
package hostfile

import "errors"

// ErrInvalidPath rejects symlinks and mismatched file/directory types.
var ErrInvalidPath = errors.New("private storage requires a regular file in a real directory")

// ProtectDir leaves an existing real folder to the current user alone.
func ProtectDir(path string) error { return protect(path, true) }

// ProtectFile leaves an existing regular file to the current user alone.
func ProtectFile(path string) error { return protect(path, false) }
