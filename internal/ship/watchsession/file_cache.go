package watchsession

import (
	"bytes"
	"context"
	"strings"

	"github.com/DevWolk/garminctl/internal/ship/device"
)

// Invalidate removes one case-insensitive path and advances the generation so
// an older in-flight read cannot publish.
func (s *Session) Invalidate(p string) {
	s.cacheMu.Lock()
	defer s.cacheMu.Unlock()

	s.generation++
	delete(s.files, strings.ToLower(p))
}

// Refresh drops all raw files, without USB I/O.
func (s *Session) Refresh() {
	s.cacheMu.Lock()
	defer s.cacheMu.Unlock()

	s.generation++
	s.files = map[string][]byte{}
}

// ReadCached returns the bytes of a file as it or ReadFresh last read them in this
// session, and reads them from the watch when they have not.
func (s *Session) ReadCached(ctx context.Context, p string) ([]byte, error) {
	return s.readThrough(ctx, p, true)
}

// ReadFresh reads a file from the watch and keeps it for ReadCached.
func (s *Session) ReadFresh(ctx context.Context, p string) ([]byte, error) {
	return s.readThrough(ctx, p, false)
}

// readThrough returns independently owned bytes, populating the raw cache only
// if its generation survives the read.
func (s *Session) readThrough(ctx context.Context, p string, allowCached bool) ([]byte, error) {
	key := strings.ToLower(p)

	s.cacheMu.Lock()
	generation := s.generation
	cached, ok := s.files[key]
	s.cacheMu.Unlock()

	if allowCached && ok {
		return bytes.Clone(cached), nil
	}

	data, err := s.dev.Read(ctx, p)
	if err != nil {
		return nil, device.Named("read", p, s.notice(err))
	}

	s.cacheMu.Lock()
	defer s.cacheMu.Unlock()

	// The caller owns the transport's buffer; the cache keeps the only copy.
	if s.generation == generation {
		s.files[key] = bytes.Clone(data)
	}

	return data, nil
}
