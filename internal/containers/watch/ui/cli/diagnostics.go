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

// hidden lists a folder as the vendor's MTP operation does, with what an ordinary
// listing leaves out. -write-test writes, reads and deletes a temporary file too.
func (c *Commands) hidden(ctx context.Context, line *clix.Line) error {
	writeTest := line.Bool("write-test", false, "write and delete a temporary file in the folder")

	words, err := line.Read(1, 1)
	if err != nil {
		return err
	}

	path, listing := words[0], c.printHidden(words[0])

	_, err = c.Manager.Use(ctx, func(ctx context.Context, sess *watchsession.Session) (any, error) {
		if *writeTest {
			return nil, c.Actions.TestHiddenWrite.Run(ctx, sess, path, c.printHiddenTest(listing))
		}

		return nil, c.Actions.ListHidden.Run(ctx, sess, path, listing)
	})

	return err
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

// mtp runs one raw PTP operation; the opcode and the parameters are hexadecimal.
func (c *Commands) mtp(ctx context.Context, line *clix.Line) error {
	words, err := line.Read(1, clix.Any)
	if err != nil {
		return err
	}

	nums := make([]uint32, 0, len(words))

	for _, word := range words {
		n, err := parseHex32(word)
		if err != nil {
			return clix.UsageErrorf("%v", err)
		}

		nums = append(nums, n)
	}

	reply, err := c.Manager.Use(ctx, func(ctx context.Context, sess *watchsession.Session) (*watch.MTPReply, error) {
		return c.Actions.ReadMTP.Run(ctx, sess, nums[0], nums[1:])
	})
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
