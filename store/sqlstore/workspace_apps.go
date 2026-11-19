// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package sqlstore

import (
	"context"
)

func (w *workspaceRepository) RemoveUserFromWorkspaceApps(ctx context.Context, workspaceID, userID string) error {
	_, err := w.Db.ExecContext(ctx, `
		DELETE m FROM workspace_app_members m
		INNER JOIN workspace_apps a ON a.id = m.app_id
		WHERE a.workspace_id = ? AND m.user_id = ?`,
		workspaceID, userID,
	)
	return err
}
