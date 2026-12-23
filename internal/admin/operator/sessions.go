package operator

import (
	"crypto/rand"
	"encoding/base64"
	"maps"
	"sync"
	"time"
)

// Sessions are the operator's, in memory: a restart of the admin ends them. One ends when it is not used for a while, and
// at a set age however it is used, since a page left open asks things by itself.
type Sessions struct {
	Idle, Most time.Duration

	mu   sync.Mutex
	open map[string]session
}

type session struct {
	since, seen time.Time
	password    int64 // the version of the credentials it was opened with
}

func (s *Sessions) alive(one session, password int64, now time.Time) bool {
	return one.password == password && now.Sub(one.seen) < s.Idle && now.Sub(one.since) < s.Most
}

// Open gives the token of a new one.
func (s *Sessions) Open(password int64) string {
	random := make([]byte, 32)
	_, _ = rand.Read(random)
	token, now := base64.RawURLEncoding.EncodeToString(random), time.Now()
	s.mu.Lock()
	defer s.mu.Unlock()
	maps.DeleteFunc(s.open, func(_ string, one session) bool { return !s.alive(one, one.password, now) })
	if s.open == nil {
		s.open = map[string]session{}
	}
	s.open[token] = session{since: now, seen: now, password: password}
	return token
}

// Alive says whether a token is a session's now, which does not count as using it.
func (s *Sessions) Alive(token string, password int64) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	one, is := s.open[token]
	return is && s.alive(one, password, time.Now())
}

// Use is Alive for a request of the operator's: the session is used.
func (s *Sessions) Use(token string, password int64) bool {
	now := time.Now()
	s.mu.Lock()
	defer s.mu.Unlock()
	one, is := s.open[token]
	if !is {
		return false
	}
	if !s.alive(one, password, now) {
		delete(s.open, token)
		return false
	}
	one.seen = now
	s.open[token] = one
	return true
}

// Close ends one.
func (s *Sessions) Close(token string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.open, token)
}
