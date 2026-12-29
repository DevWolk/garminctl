package cli

import (
	"context"
	"encoding/hex"
	"fmt"
	"strconv"
	"strings"

	"github.com/DevWolk/garminctl/internal/containers/watch"
	"github.com/DevWolk/garminctl/internal/ship/clix"
	"github.com/DevWolk/garminctl/internal/ship/device"
	"github.com/DevWolk/garminctl/internal/ship/watchsession"
)

// Hidden uses the vendor MTP listing to include hidden folders.
// -write-test writes, reads and deletes a temporary file in the same session.
func (c *Commands) Hidden(ctx context.Context, sess *watchsession.Session, args []string) error {
	fs := c.flagSet("hidden")
	writeTest := fs.Bool("write-test", false, "write and delete a temporary file in the folder")

	if err := clix.ParseFlags(fs, clix.FlagsFirst(fs, args)); err != nil {
		return err
	}

	if fs.NArg() != 1 {
		return clix.UsageErrorf("usage: hidden [-write-test] PATH")
	}

	path, listing := fs.Arg(0), c.printHidden(fs.Arg(0))
	if *writeTest {
		return c.Actions.TestHiddenWrite.Run(ctx, sess, path, c.printHiddenTest(listing))
	}

	return c.Actions.ListHidden.Run(ctx, sess, path, listing)
}

func (c *Commands) printHidden(path string) watch.HiddenObserver {
	return watch.HiddenObserver{
		Found: func(storage, handle uint32) {
			c.Out.Printf("%s: storage 0x%08X handle 0x%08X\n", path, storage, handle)
		},
		Listed: func(files []device.MTPObject) {
			for _, k := range files {
				c.Out.Printf("  0x%08X  %-24s %s %d\n", k.Handle, k.Name, onOff(k.IsDir(), "dir ", "file"), k.Size)
			}
		},
	}
}

func (c *Commands) printHiddenTest(listing watch.HiddenObserver) watch.HiddenTestObserver {
	return watch.HiddenTestObserver{
		HiddenObserver: listing,
		Leftover: func(old device.MTPObject) {
			c.Out.Printf("leftover %s (handle 0x%08X, %d bytes) from an earlier run: deleting\n", old.Name, old.Handle, old.Size)
		},
		Wrote: func(name string, handle uint32, bytes int) {
			c.Out.Printf("wrote %s as handle 0x%08X (%d bytes)\n", name, handle, bytes)
		},
		Checked: func(file device.MTPObject, found bool, err error) {
			c.Out.Printf("listed after write: found=%v size=%d err=%v\n", found, file.Size, err)
		},
		ReadBack: func(bytes int, identical bool, err error) {
			c.Out.Printf("read back: %d bytes, identical=%v, err=%v\n", bytes, identical, err)
		},
		TestEnded: func(stillListed bool, err error) {
			c.Out.Printf("deleted; listed after delete: found=%v err=%v\n", stillListed, err)
		},
	}
}

// MTP reads a raw PTP operation; opcodes and parameters use hexadecimal.
func (c *Commands) MTP(ctx context.Context, sess *watchsession.Session, args []string) error {
	if !sess.SupportsRawMTP() || len(args) < 1 {
		return clix.UsageErrorf("usage: mtp OPCODE [PARAM...]  (requires the Windows MTP bridge)")
	}

	nums := make([]uint32, 0, len(args))

	for _, a := range args {
		n, err := parseHex32(a)
		if err != nil {
			return err
		}

		nums = append(nums, n)
	}

	reply, err := c.Actions.ReadMTP.Run(ctx, sess, nums[0], nums[1:])
	if err != nil {
		return err
	}

	c.Out.Printf("response 0x%04X params %v, %d bytes\n%s", reply.Code, reply.Params, len(reply.Data), hex.Dump(reply.Data))

	return nil
}

// parseHex32 parses a hex number with or without a 0x prefix.
func parseHex32(s string) (uint32, error) {
	n, err := strconv.ParseUint(strings.TrimPrefix(s, "0x"), 16, 32)
	if err != nil {
		return 0, fmt.Errorf("%q: %w", s, err)
	}

	return uint32(n), nil
}

func onOff(b bool, yes, no string) string {
	if b {
		return yes
	}

	return no
}
