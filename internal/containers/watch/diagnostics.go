package watch

import (
	"bytes"
	"context"
	"errors"
	"fmt"

	"github.com/DevWolk/garminctl/internal/ship/device"
	"github.com/DevWolk/garminctl/internal/ship/refusal"
	"github.com/DevWolk/garminctl/internal/ship/watchsession"
)

// hiddenTestFile is written, read back and deleted by the write test.
const hiddenTestFile = "GCTLTEST.TMP"

// ListHiddenAction lists a folder with what an ordinary listing leaves out.
type ListHiddenAction struct{}

// Run lists the folder at path, which may be hidden itself.
func (ListHiddenAction) Run(ctx context.Context, sess *watchsession.Session, path string) ([]device.Entry, error) {
	entries, err := sess.ListHidden(ctx, path)

	return entries, usbOnly(err)
}

// HiddenWriteTestAction checks whether such a folder takes a file, the way an app
// is installed.
type HiddenWriteTestAction struct{}

// Run writes a temporary file, reads it back and deletes it. intact is false when the
// watch gives back other bytes than it took, as it does in its app folder.
func (HiddenWriteTestAction) Run(ctx context.Context, sess *watchsession.Session, path string) (intact bool, err error) {
	data := bytes.Repeat([]byte("garminctl write test\n"), 50)

	if err := sess.WriteHidden(ctx, path, hiddenTestFile, data); err != nil {
		return false, usbOnly(fmt.Errorf("write %s: %w", hiddenTestFile, err))
	}

	back, err := sess.ReadHidden(ctx, path, hiddenTestFile)
	if err == nil && len(back) != len(data) {
		err = fmt.Errorf("%d bytes came back for the %d written", len(back), len(data))
	}

	return bytes.Equal(back, data), errors.Join(err, sess.DeleteHidden(ctx, path, hiddenTestFile))
}

// usbOnly explains the error of a folder of files, which hides nothing.
func usbOnly(err error) error {
	if errors.Is(err, watchsession.ErrCapabilityUnavailable) {
		return refusal.Unsupportedf("hidden needs a watch on USB")
	}

	return err
}

// MTPReply is the watch's answer to a raw operation.
type MTPReply struct {
	Code   uint32
	Params []uint32
	Data   []byte
}

// ReadMTPAction reads one raw PTP operation.
type ReadMTPAction struct{}

// Run sends the operation with its parameters.
func (ReadMTPAction) Run(ctx context.Context, sess *watchsession.Session, operation uint32, params []uint32) (*MTPReply, error) {
	data, code, answer, err := sess.RawMTPRead(ctx, operation, params)
	if errors.Is(err, watchsession.ErrCapabilityUnavailable) {
		return nil, refusal.Unsupportedf("mtp requires the Windows MTP bridge")
	}

	if err != nil {
		return nil, err
	}

	return &MTPReply{Code: code, Params: answer, Data: data}, nil
}
