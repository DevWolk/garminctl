package watchsession

import (
	"bytes"
	"context"
	"fmt"
	"strings"
)

// CacheGeneration names the state of the cached files: it grows with every
// change this session makes and with every Invalidate and Refresh.
func (s *Session) CacheGeneration() uint64 {
	s.cacheMu.Lock()
	defer s.cacheMu.Unlock()

	return s.generation
}

// Invalidate removes one case-insensitive path and advances the generation so
// an older in-flight read cannot publish. It returns the new generation.
func (s *Session) Invalidate(p string) uint64 {
	s.cacheMu.Lock()
	defer s.cacheMu.Unlock()

	s.generation++
	delete(s.files, strings.ToLower(p))

	return s.generation
}

// Refresh drops all raw files and returns the new generation, without USB I/O.
func (s *Session) Refresh() uint64 {
	s.cacheMu.Lock()
	defer s.cacheMu.Unlock()

	s.generation++
	s.files = map[string][]byte{}

	return s.generation
}

// ReadThrough returns independently owned bytes, populating the raw cache only
// if its generation survives the read. allowCached=false bypasses lookup but
// still populates the cache, so a fresh read also serves later cached reads.
func (s *Session) ReadThrough(ctx context.Context, p string, allowCached bool) ([]byte, error) {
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
		return nil, fmt.Errorf("read %s: %w", p, s.notice(err))
	}

	s.cacheMu.Lock()
	defer s.cacheMu.Unlock()

	// The caller owns the transport's buffer; the cache keeps the only copy.
	if s.generation == generation {
		s.files[key] = bytes.Clone(data)
	}

	return data, nil
}
