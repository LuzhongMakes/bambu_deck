package cloudcamera

import (
	"context"
	"errors"
	"strings"
	"sync"
	"time"
)

var ErrCredentialsUnavailable = errors.New("cloud camera credentials unavailable")

type CredentialLoader func() (map[string]any, error)

type credentialEntry struct {
	raw        map[string]any
	fetchedAt  time.Time
	retryAfter time.Time
	errText    string
}

type credentialFlight struct {
	done chan struct{}
}

type CredentialCache struct {
	ttl     time.Duration
	backoff time.Duration
	mu      sync.Mutex
	entries map[string]credentialEntry
	flights map[string]*credentialFlight
}

func NewCredentialCache(ttl time.Duration, failureBackoff time.Duration) *CredentialCache {
	if ttl < time.Minute {
		ttl = time.Hour
	}
	if failureBackoff < 5*time.Second {
		failureBackoff = 5 * time.Minute
	}
	return &CredentialCache{
		ttl: ttl, backoff: failureBackoff,
		entries: map[string]credentialEntry{}, flights: map[string]*credentialFlight{},
	}
}

func (c *CredentialCache) Get(ctx context.Context, key string, force bool, loader CredentialLoader) (map[string]any, error) {
	key = strings.TrimSpace(key)
	for {
		now := time.Now()
		c.mu.Lock()
		entry := c.entries[key]
		if len(entry.raw) > 0 && !force && now.Sub(entry.fetchedAt) < c.ttl {
			raw := entry.raw
			c.mu.Unlock()
			return raw, nil
		}
		if now.Before(entry.retryAfter) {
			c.mu.Unlock()
			if len(entry.raw) > 0 {
				return entry.raw, nil
			}
			return nil, errors.Join(ErrCredentialsUnavailable, errors.New(entry.errText))
		}
		if flight := c.flights[key]; flight != nil {
			done := flight.done
			c.mu.Unlock()
			select {
			case <-done:
				force = false
				continue
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		}
		flight := &credentialFlight{done: make(chan struct{})}
		c.flights[key] = flight
		c.mu.Unlock()

		raw, err := loader()
		c.mu.Lock()
		previous := c.entries[key]
		if err != nil || len(raw) == 0 {
			if err == nil {
				err = errors.New("拓竹云未返回有效的摄像头凭据")
			}
			previous.retryAfter = time.Now().Add(c.backoff)
			previous.errText = err.Error()
			c.entries[key] = previous
			delete(c.flights, key)
			close(flight.done)
			c.mu.Unlock()
			if len(previous.raw) > 0 {
				return previous.raw, nil
			}
			return nil, errors.Join(ErrCredentialsUnavailable, err)
		}
		c.entries[key] = credentialEntry{raw: raw, fetchedAt: time.Now()}
		delete(c.flights, key)
		close(flight.done)
		c.mu.Unlock()
		return raw, nil
	}
}

func (c *CredentialCache) Clear() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.entries = map[string]credentialEntry{}
}
