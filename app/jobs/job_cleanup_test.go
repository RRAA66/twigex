// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package jobs

import (
	"context"
	"errors"
	"testing"

	"github.com/twigex/twigex/model"
	"github.com/twigex/twigex/store"
)

type fakeOldJobs struct {
	store.JobsStore
	err error
}

func (f fakeOldJobs) DeleteOld(int64) error {
	return f.err
}

func TestCleanupJobRunsEverySweepEvenWhenOldJobsFail(t *testing.T) {
	var forms, apps int
	failure := errors.New("database gone")

	err := NewCleanupJob(fakeOldJobs{err: failure},
		func(context.Context) error { forms++; return nil },
		func(context.Context) error { apps++; return nil },
	).Run(context.Background(), &model.Job{})

	if !errors.Is(err, failure) {
		t.Errorf("Run answered %v, want the old jobs' error", err)
	}
	if forms != 1 || apps != 1 {
		t.Errorf("swept forms %d and apps %d times, want each once", forms, apps)
	}
}

func TestCleanupJobWithoutASweepDeletesOnlyOldJobs(t *testing.T) {
	failure := errors.New("database gone")

	err := NewCleanupJob(fakeOldJobs{err: failure}).Run(context.Background(), &model.Job{})

	if !errors.Is(err, failure) {
		t.Errorf("Run answered %v, want the old jobs' error", err)
	}
}
