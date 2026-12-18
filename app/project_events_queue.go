// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package app

import (
	"sync"

	"github.com/twigex/twigex/tlog"
)

// publishQueue sends the live updates of saved changes one at a time, in
// the order they were saved, apart from the requests that saved them: a
// write does not wait while its change is worked out for every online
// member.
type publishQueue struct {
	jobs    chan func()
	pending sync.WaitGroup
}

func newPublishQueue() *publishQueue {
	q := &publishQueue{jobs: make(chan func(), 4096)}
	go q.run()

	return q
}

func (q *publishQueue) run() {
	for job := range q.jobs {
		q.do(job)
	}
}

func (q *publishQueue) do(job func()) {
	defer q.pending.Done()
	defer func() {
		if r := recover(); r != nil {
			tlog.Errorw("Failed to send a live update", "panic", r)
		}
	}()

	job()
}

// add queues a send. A full queue makes the write wait for room.
func (q *publishQueue) add(job func()) {
	q.pending.Add(1)
	q.jobs <- job
}

// wait returns once every send queued so far is done.
func (q *publishQueue) wait() {
	q.pending.Wait()
}
