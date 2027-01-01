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
	"github.com/DevWolk/garminctl/internal/ship/refusal"
	"github.com/DevWolk/garminctl/internal/ship/watchsession"
)

// hidden lists a folder with what an ordinary listing leaves out. -write-test
// first writes, reads and deletes a temporary file in it.
func (c *Commands) hidden(ctx context.Context, line *clix.Line) error {
	writeTest := line.Bool("write-test", false, "write, read and delete a temporary file in the folder")

	words, err := line.Read(1, 1)
	if err != nil {
		return err
	}

	entries, err := c.Manager.Use(ctx, func(ctx context.Context, sess *watchsession.Session) ([]device.Entry, error) {
		if *writeTest {
			intact, err := c.Actions.TestHiddenWrite.Run(ctx, sess, words[0])
			if err != nil {
				return nil, err
			}

			c.ErrOut.Println("a temporary file was written, read back and deleted")

			if !intact {
				c.ErrOut.Println("the watch gave back other bytes than were written")
			}
		}

		return c.Actions.ListHidden.Run(ctx, sess, words[0])
	})
	if err != nil {
		return err
	}

	return c.printEntries(entries)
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
			return refusal.Invalidf("%v", err)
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
