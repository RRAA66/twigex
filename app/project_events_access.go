// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package app

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"

	"github.com/twigex/twigex/interfaces"
	"github.com/twigex/twigex/model"
)

type publishAccessKey struct{}

// publishAccess holds the access of each set of roles for one publish and the
// publishes it makes in turn. Resolving roles reads the tables their rules and
// hidden fields reach, so it is done once for each set of roles however many
// online members hold it.
type publishAccess struct {
	mu      sync.Mutex
	byRoles map[string]interfaces.WorkspaceAccess
}

func withPublishAccess(ctx context.Context) context.Context {
	if _, ok := ctx.Value(publishAccessKey{}).(*publishAccess); ok {
		return ctx
	}

	return context.WithValue(ctx, publishAccessKey{}, &publishAccess{byRoles: map[string]interfaces.WorkspaceAccess{}})
}

// membersAccess resolves the access of each member, sharing it between the
// members who hold the same roles.
func (a *App) membersAccess(ctx context.Context, members []model.User, workspaceID string) map[string]interfaces.WorkspaceAccess {
	held, _ := withPublishAccess(ctx).Value(publishAccessKey{}).(*publishAccess)
	inputs := a.buildAccessInputs(ctx, members, workspaceID)

	access := make(map[string]interfaces.WorkspaceAccess, len(members))
	for _, user := range members {
		access[user.ID] = held.resolve(a, workspaceID, inputs[user.ID])
	}

	return access
}

func (p *publishAccess) resolve(a *App, workspaceID string, in interfaces.AccessInput) interfaces.WorkspaceAccess {
	if in.Unread {
		return a.resolveAccess(in)
	}

	key := rolesKey(workspaceID, in.Roles)

	p.mu.Lock()
	defer p.mu.Unlock()

	if access, ok := p.byRoles[key]; ok {
		return access
	}

	access := &sharedAccess{
		WorkspaceAccess: a.resolveAccess(in),
		key:             key,
		standIn:         "stand-in-" + model.NewID(),
		scopes:          map[string]model.SQLFilter{},
	}
	p.byRoles[key] = access

	return access
}

// The rest of an input is read for its roles, so the roles alone tell apart
// what members see.
func rolesKey(workspaceID string, roles []model.ProjectWorkspaceRole) string {
	names := make([]string, 0, len(roles))
	for _, r := range roles {
		names = append(names, r.ID+"/"+r.Name)
	}

	slices.Sort(names)

	return workspaceID + "|" + strings.Join(names, "|")
}

// sharedAccess is the access of the members who hold the same roles. Their
// row scopes differ only in the user an owner column is compared with, so
// each table's scope is worked out once, for a stand-in user, and each member
// is put in its place.
type sharedAccess struct {
	interfaces.WorkspaceAccess
	key     string
	standIn string

	mu     sync.Mutex
	scopes map[string]model.SQLFilter
}

func (s *sharedAccess) scope(a *App, userID, tableID string) model.SQLFilter {
	s.mu.Lock()
	filter, ok := s.scopes[tableID]
	s.mu.Unlock()

	if !ok {
		filter = a.scopeFilter(s, s.standIn, tableID)

		s.mu.Lock()
		s.scopes[tableID] = filter
		s.mu.Unlock()
	}

	args := slices.Clone(filter.Args)
	for i, arg := range args {
		if arg == s.standIn {
			args[i] = userID
		}
	}

	return model.SQLFilter{SQL: filter.SQL, Args: args}
}

// copyKey tells apart the members whose own copy of a task change may
// differ: by their roles, and by the rows they see of the tables the task
// links to and its rollups read.
func (a *App) copyKey(access interfaces.WorkspaceAccess, userID string, tables []string) string {
	shared, ok := access.(*sharedAccess)
	if !ok {
		return "user|" + userID
	}

	var b strings.Builder
	b.WriteString(shared.key)
	for _, tableID := range tables {
		b.WriteString("|" + tableID + ":" + scopeKey(a.rowScopeFilter(access, userID, tableID)))
	}

	return b.String()
}

func scopeKey(filter model.SQLFilter) string {
	return fmt.Sprintf("%s %q", filter.SQL, filter.Args)
}
