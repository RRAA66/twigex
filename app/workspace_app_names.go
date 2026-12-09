// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package app

import (
	"context"
	"net/http"
	"strings"

	"github.com/twigex/twigex/model"
	"github.com/twigex/twigex/tlog"
)

// addsRows reports whether a section of this type adds rows to its table;
// a list only picks rows that exist.
func addsRows(s model.WorkspaceAppSection) bool {
	return s.TableID != "" && s.SectionType != "list"
}

func showsName(s model.WorkspaceAppSection) bool {
	for _, f := range s.Fields {
		if f.HeaderName == "name" && f.Visible {
			return true
		}
	}

	return false
}

func sectionTitleOf(s model.WorkspaceAppSection) string {
	for _, n := range []string{s.Name, s.TableDisplayName, s.TableID} {
		if n != "" {
			return n
		}
	}

	return ""
}

// checkAppSectionNames refuses a section that adds rows to a table that
// names no row by a rule when it does not show the Name field: every row
// needs a name, and the submitter is the only one who can give it. A section
// the saved app already had in that state is left as it was, so an app made
// before this rule can still be saved; only a new or changed one is refused.
func (a *App) checkAppSectionNames(ctx context.Context, sections []model.WorkspaceAppSection, current []model.WorkspaceAppSection) *model.AppError {
	grandfathered := map[string]string{}
	for _, c := range current {
		if addsRows(c) && !showsName(c) {
			grandfathered[c.ID] = c.TableID
		}
	}

	var missing []model.WorkspaceAppSection
	for _, s := range sections {
		if !addsRows(s) || showsName(s) {
			continue
		}

		if table, ok := grandfathered[s.ID]; ok && s.ID != "" && table == s.TableID {
			continue
		}

		missing = append(missing, s)
	}

	if len(missing) == 0 {
		return nil
	}

	ids := make([]string, 0, len(missing))
	for _, s := range missing {
		ids = append(ids, s.TableID)
	}

	rules, err := a.Store.Workspace.GetTableRules(ctx, ids)
	if err != nil {
		tlog.Errorw("Failed to read table rules to check app section names", "error", err)
		return model.NewAppError("workspace.app_retrieval_failed", http.StatusInternalServerError)
	}

	named := map[string]bool{}
	for _, r := range rules {
		named[r.TableID] = r.Rules.NameFrom != nil && r.Rules.NameFrom.Field != ""
	}

	for _, s := range missing {
		if !named[s.TableID] {
			return model.NewAppErrorWithParams("workspace.app_section_name_required", http.StatusBadRequest,
				map[string]any{"Section": sectionTitleOf(s)})
		}
	}

	return nil
}

// checkAppRowName refuses a row that would be saved without a name when no
// rule of its table names it. A name rule is trusted: it works from values
// the save itself may still fetch or calculate.
func checkAppRowName(s *appSubmitSection, answers map[string]interface{}) *model.AppError {
	if s.NameFillField != "" {
		return nil
	}

	if name, _ := answers["name"].(string); strings.TrimSpace(name) != "" {
		return nil
	}

	return model.NewAppErrorWithParams("workspace.app_submit_name_required", http.StatusBadRequest,
		map[string]any{"Section": sectionTitleOf(s.WorkspaceAppSection)})
}
