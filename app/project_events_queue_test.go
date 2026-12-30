// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package app

func (q *publishQueue) wait() {
	q.pending.Wait()
}
