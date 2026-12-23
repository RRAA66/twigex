// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package app

import (
	"slices"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/twigex/twigex/model"
)

// roleRulesCache keeps what a workspace's roles hold, read to build the
// access of their members, until a role or one of its table permissions,
// field permissions, row rules or status moves changes. Every change
// published builds the access of every online member, so it reads them
// once instead of for every change.
type roleRulesCache struct {
	version atomic.Uint64

	mu      sync.Mutex
	byNames map[string]heldRoles
	byIDs   map[string]heldRoleRules
}

type heldRoles struct {
	version uint64
	roles   []model.ProjectWorkspaceRole
}

type heldRoleRules struct {
	version uint64
	rules   roleRules
}

// roleRules is what a set of per-table roles holds besides the roles.
type roleRules struct {
	tablePerms  []model.TablePermission
	rowRules    []model.RowRule
	fieldPerms  []model.FieldPermission
	statusMoves []model.StatusMove
}

// roleRulesChanged has the roles read again the next time, once a role or
// one of its rules is saved.
func (a *App) roleRulesChanged() {
	a.roleRules.version.Add(1)
}

func cacheKey(workspaceID string, parts []string) string {
	sorted := slices.Clone(parts)
	slices.Sort(sorted)

	return workspaceID + "|" + strings.Join(sorted, "|")
}

// roles gives the workspace's roles of the names, read by load unless held
// since the last change. The version is taken before the read, so a change
// saved while it runs has them read again.
func (c *roleRulesCache) roles(workspaceID string, names []string, load func() ([]model.ProjectWorkspaceRole, error)) ([]model.ProjectWorkspaceRole, error) {
	key := cacheKey(workspaceID, names)
	version := c.version.Load()

	c.mu.Lock()
	held, ok := c.byNames[key]
	c.mu.Unlock()

	if ok && held.version == version {
		return held.roles, nil
	}

	roles, err := load()
	if err != nil {
		return nil, err
	}

	c.mu.Lock()
	if c.byNames == nil {
		c.byNames = map[string]heldRoles{}
	}

	c.byNames[key] = heldRoles{version: version, roles: roles}
	c.mu.Unlock()

	return roles, nil
}

// rules gives what the roles of the ids hold, read by load unless held since
// the last change.
func (c *roleRulesCache) rules(workspaceID string, roleIDs []string, load func() (roleRules, error)) (roleRules, error) {
	key := cacheKey(workspaceID, roleIDs)
	version := c.version.Load()

	c.mu.Lock()
	held, ok := c.byIDs[key]
	c.mu.Unlock()

	if ok && held.version == version {
		return held.rules, nil
	}

	rules, err := load()
	if err != nil {
		return roleRules{}, err
	}

	c.mu.Lock()
	if c.byIDs == nil {
		c.byIDs = map[string]heldRoleRules{}
	}

	c.byIDs[key] = heldRoleRules{version: version, rules: rules}
	c.mu.Unlock()

	return rules, nil
}
