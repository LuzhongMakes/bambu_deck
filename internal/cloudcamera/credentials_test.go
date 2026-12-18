package cloudcamera

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestCredentialCacheReusesValue(t *testing.T) {
	cache := NewCredentialCache(time.Hour, time.Minute)
	var calls atomic.Int32
	loader := func() (map[string]any, error) {
		calls.Add(1)
		return map[string]any{"ttcode": "cached"}, nil
	}
	for range 2 {
		raw, err := cache.Get(context.Background(), "1:SERIAL", false, loader)
		if err != nil || raw["ttcode"] != "cached" {
			t.Fatalf("unexpected cache result: raw=%#v err=%v", raw, err)
		}
	}
	if calls.Load() != 1 {
		t.Fatalf("loader called %d times", calls.Load())
	}
}

func TestCredentialCacheCollapsesConcurrentLoads(t *testing.T) {
	cache := NewCredentialCache(time.Hour, time.Minute)
	var calls atomic.Int32
	entered := make(chan struct{})
	release := make(chan struct{})
	loader := func() (map[string]any, error) {
		if calls.Add(1) == 1 {
			close(entered)
		}
		<-release
		return map[string]any{"ttcode": "single-flight"}, nil
	}
	var wg sync.WaitGroup
	wg.Add(2)
	for range 2 {
		go func() {
			defer wg.Done()
			if _, err := cache.Get(context.Background(), "1:SERIAL", false, loader); err != nil {
				t.Errorf("get credentials: %v", err)
			}
		}()
	}
	<-entered
	close(release)
	wg.Wait()
	if calls.Load() != 1 {
		t.Fatalf("loader called %d times", calls.Load())
	}
}

func TestCredentialCacheUsesStaleValueAndBacksOff(t *testing.T) {
	cache := NewCredentialCache(time.Minute, 5*time.Minute)
	if _, err := cache.Get(context.Background(), "1:SERIAL", false, func() (map[string]any, error) {
		return map[string]any{"ttcode": "stale"}, nil
	}); err != nil {
		t.Fatal(err)
	}
	var calls atomic.Int32
	limited := func() (map[string]any, error) {
		calls.Add(1)
		return nil, errors.New("HTTP 429")
	}
	raw, err := cache.Get(context.Background(), "1:SERIAL", true, limited)
	if err != nil || raw["ttcode"] != "stale" {
		t.Fatalf("stale fallback failed: raw=%#v err=%v", raw, err)
	}
	raw, err = cache.Get(context.Background(), "1:SERIAL", true, limited)
	if err != nil || raw["ttcode"] != "stale" || calls.Load() != 1 {
		t.Fatalf("backoff failed: raw=%#v err=%v calls=%d", raw, err, calls.Load())
	}
}
