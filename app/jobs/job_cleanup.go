// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package jobs

import (
	"context"
	"errors"
	"time"

	"github.com/twigex/twigex/model"
	"github.com/twigex/twigex/store"
)

const (
	jobRetention    = 24 * time.Hour
	cleanupInterval = time.Hour
)

type CleanupJob struct {
	store  store.JobsStore
	sweeps []func(context.Context) error
}

// NewCleanupJob gives a job that deletes old jobs and runs each sweep of old
// pending uploads.
func NewCleanupJob(store store.JobsStore, sweeps ...func(context.Context) error) CleanupJob {
	return CleanupJob{store: store, sweeps: sweeps}
}

func (j CleanupJob) Type() string {
	return model.JobTypeCleanupJobs
}

func (j CleanupJob) Schedule() (time.Duration, bool) {
	return cleanupInterval, true
}

func (j CleanupJob) Run(ctx context.Context, job *model.Job) error {
	errs := []error{j.store.DeleteOld(time.Now().Add(-jobRetention).Unix())}
	for _, sweep := range j.sweeps {
		errs = append(errs, sweep(ctx))
	}

	return errors.Join(errs...)
}
