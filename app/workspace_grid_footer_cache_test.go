// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package app

import (
	"context"
	"errors"
	"testing"
	"time"
)

// A request waiting for a footer another is working out must not wait past
// its own end, nor for good when that work panics, and a footer whose work
// panicked must be worked out again, not kept.
func TestAFooterWaiterIsNotLeftWaiting(t *testing.T) {
	var c footerCache
	started := make(chan struct{})
	release := make(chan struct{})
	panicked := make(chan any, 1)
	go func() {
		defer func() { panicked <- recover() }()

		_, _ = c.get(context.Background(), "k", func() (map[string]any, error) {
			close(started)
			<-release
			panic("work failed")
		})
	}()

	<-started

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := c.get(ctx, "k", func() (map[string]any, error) { return nil, nil }); !errors.Is(err, context.Canceled) {
		t.Errorf("a waiter whose request ended got %v, want it to stop waiting", err)
	}

	errAgain := errors.New("worked out again")
	waited := make(chan error, 1)
	go func() {
		_, err := c.get(context.Background(), "k", func() (map[string]any, error) { return nil, errAgain })
		waited <- err
	}()

	close(release)
	if p := <-panicked; p == nil {
		t.Fatal("the work did not panic")
	}

	select {
	case err := <-waited:
		if !errors.Is(err, errAgain) {
			t.Errorf("a waiter on a panicked footer got %v, want it worked out again", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("a waiter on a panicked footer was left waiting")
	}

	want := map[string]any{"total": 3.0}
	worked := false
	_, err := c.get(context.Background(), "k", func() (map[string]any, error) {
		worked = true

		return want, nil
	})
	if err != nil || !worked {
		t.Errorf("after the panic the footer was kept, not worked out again: err %v, worked %v", err, worked)
	}
}
