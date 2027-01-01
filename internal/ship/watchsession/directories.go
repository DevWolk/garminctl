package watchsession

import (
	"context"
	"errors"
	"strings"

	"github.com/DevWolk/garminctl/internal/ship/device"
)

// EnsureDir creates every missing segment of dir on the watch.
func (s *Session) EnsureDir(ctx context.Context, dir string) error {
	cur := ""

	for seg := range strings.SplitSeq(dir, "/") {
		if seg == "" {
			continue
		}

		if cur == "" {
			cur = seg
		} else {
			cur += "/" + seg
		}

		if _, err := s.Stat(ctx, cur); err == nil {
			continue
		} else if !errors.Is(err, device.ErrNotFound) {
			return device.Named("stat", cur, err)
		}

		if err := s.Mkdir(ctx, cur); err != nil {
			return device.Named("mkdir", cur, err)
		}
	}

	return nil
}
