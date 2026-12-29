package watch

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/DevWolk/garminctl/internal/ship/device"
	"github.com/DevWolk/garminctl/internal/ship/watchsession"
)

// hiddenTestFile is written, read back and deleted by the write test.
const hiddenTestFile = "GCTLTEST.TMP"

// HiddenRequest names a folder, which may be hidden from ordinary listings.
type HiddenRequest struct {
	Path string
	// WriteTest writes, reads and deletes a temporary file in the folder.
	WriteTest bool
}

// HiddenObserver receives each step while the watch is held, so the steps
// before a failure are known.
type HiddenObserver struct {
	Found     func(storage, handle uint32)
	Listed    func([]device.MTPObject)
	Leftover  func(device.MTPObject) // of an earlier test, deleted next
	Wrote     func(name string, handle uint32, bytes int)
	Checked   func(file device.MTPObject, found bool, err error)
	ReadBack  func(bytes int, identical bool, err error)
	TestEnded func(stillListed bool, err error)
}

// HiddenAction lists a folder through the vendor's MTP operations and can test
// writing to it, all in one session.
type HiddenAction struct{}

// Run reports to observer, whose functions are all required.
func (HiddenAction) Run(ctx context.Context, sess *watchsession.Session, request HiddenRequest, observer HiddenObserver) error {
	err := sess.WithDiagnostics(ctx, func(dev *watchsession.Diagnostics) error {
		storage, handle, err := walkHidden(dev, request.Path)
		if err != nil {
			return err
		}

		observer.Found(storage, handle)

		kids, err := dev.AllChildren(storage, handle)
		if err != nil {
			return err
		}

		observer.Listed(kids)

		if !request.WriteTest {
			return nil
		}

		return testHiddenWrite(dev, storage, handle, observer)
	})
	if errors.Is(err, watchsession.ErrCapabilityUnavailable) {
		return errors.New("hidden requires the Windows MTP bridge")
	}

	return err
}

// walkHidden resolves a watch path to its storage and object handle, passing
// through hidden folders.
func walkHidden(dev *watchsession.Diagnostics, p string) (storage, handle uint32, err error) {
	parts := strings.Split(strings.Trim(p, "/"), "/")

	storage, handle, err = dev.Handles("GARMIN")
	if err != nil {
		return 0, 0, err
	}

	if !strings.EqualFold(parts[0], "GARMIN") {
		storage, handle, err = dev.Handles(parts[0])
		if err != nil {
			return 0, 0, err
		}
	}

	for _, part := range parts[1:] {
		o, found, err := dev.FindChild(storage, handle, part)
		if err != nil {
			return 0, 0, err
		}

		if !found {
			return 0, 0, fmt.Errorf("%s: no %q under handle 0x%08X", p, part, handle)
		}

		handle = o.Handle
	}

	return storage, handle, nil
}

func testHiddenWrite(dev *watchsession.Diagnostics, storage, handle uint32, observer HiddenObserver) error {
	if old, found, err := dev.FindChild(storage, handle, hiddenTestFile); err == nil && found {
		observer.Leftover(old)

		if err := dev.DeleteHandle(old.Handle); err != nil {
			return err
		}
	}

	data := []byte(strings.Repeat("garminctl write test\n", 50))

	h, err := dev.SendFile(storage, handle, hiddenTestFile, data)
	if err != nil {
		return fmt.Errorf("write test: %w", err)
	}

	observer.Wrote(hiddenTestFile, h, len(data))
	observer.Checked(dev.FindChild(storage, handle, hiddenTestFile))

	back, err := dev.ReadHandle(h)
	observer.ReadBack(len(back), string(back) == string(data), err)

	if err := dev.DeleteHandle(h); err != nil {
		return fmt.Errorf("delete test file: %w", err)
	}

	_, found, err := dev.FindChild(storage, handle, hiddenTestFile)
	observer.TestEnded(found, err)

	return nil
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
	if err != nil {
		return nil, err
	}

	return &MTPReply{Code: code, Params: answer, Data: data}, nil
}
