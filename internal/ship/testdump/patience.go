package testdump

import "time"

// Patience ends a wait of a test that would never end. It is long on purpose: a disk
// that is busy with something else can hold one write for many seconds.
const Patience = time.Minute
