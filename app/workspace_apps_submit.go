// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math"
	"math/big"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/twigex/twigex/model"
	"github.com/twigex/twigex/tlog"
)

const maxRepeatingRows = 50

// appSubmitSection is a section of the app the submitter may reach, with
// what a submission may write to its table.
type appSubmitSection struct {
	model.WorkspaceAppSection
	allowed      map[string]bool
	required     []model.WorkspaceAppSectionField
	fieldTypes   map[string]string
	fileFieldIDs map[string]string
	restricted   map[string]string
	// Link fields to a table the submitter does not see in Grid.
	unseen map[string]bool
	// The junction-backed link fields, by name, with the table each links to.
	linkFields  map[string]string
	singleLinks map[string]bool
	// optionName gives a select option's name by its options table and id.
	optionName func(linkedID, id string) (string, bool)
	// linesParent is set when the section's table holds the lines of a
	// table one of the submission's form sections adds a row to.
	linesParent bool
}

// appSubmitRow is a row the submission adds, or the records a list section
// picked.
type appSubmitRow struct {
	section *appSubmitSection
	fields  map[string]interface{}
	files   []model.WorkspaceAttachment
	picked  []string
	// Set once the row is worked out.
	id string
	// Its status is one a move locks the row on.
	locks bool
}

// A filled honeypot is dropped without an error and answered with a made-up
// id, so a bot cannot tell it was caught.
func (a *App) SubmitPublicApp(ctx context.Context, token string, req model.AppSubmitRequest, user *model.User, _ string) (string, *model.AppError) {
	if req.Honeypot != "" {
		return model.NewID(), nil
	}

	ctx, cancel := a.dbCtx(ctx)
	defer cancel()

	app, appErr := a.loadPublicApp(ctx, token, user)
	if appErr != nil {
		return "", appErr
	}
	// Counted once the app is known, so made-up tokens add no counters.
	if appErr := a.checkSubmitRateLimit(a.appSubmitLimiter(), user.ID, app.ID, "Failed to check app submit rate limit"); appErr != nil {
		return "", appErr
	}

	level, appErr := a.enforceAppAccessAndLevel(ctx, app, user)
	if appErr != nil {
		return "", appErr
	}

	sections, appErr := a.appSubmitSections(ctx, *user, app, level)
	if appErr != nil {
		return "", appErr
	}

	rows, appErr := a.checkAppSubmission(ctx, *user, app, sections, req)
	if appErr != nil {
		return "", appErr
	}

	// Checked after the answers, so a missing required field is named.
	if !hasAnswers(req.Sections) {
		return "", model.NewAppError("workspace.app_submit_invalid", http.StatusBadRequest)
	}

	write, appErr := a.appSessionWrite(ctx, *user, app, rows)
	if appErr != nil {
		return "", appErr
	}

	if appErr := a.recordAppSubmission(ctx, *user, app, write); appErr != nil {
		return "", appErr
	}

	// Sent again once locked, so open grids show the locks at once.
	for _, row := range rows {
		if row.locks {
			a.lockRowOnArrival(ctx, row.section.WorkspaceID, row.section.TableID, row.id)
			a.publishTaskRow(ctx, "task_updated", row.section.WorkspaceID, row.section.TableID, row.id)
		}
	}

	return write.Session.ID, nil
}

// hasAnswers reports whether any section sends a value or picks a record;
// a submission of nothing would record an empty session.
func hasAnswers(sections []model.AppSectionSubmit) bool {
	for _, sec := range sections {
		if len(sec.LinkedItems) > 0 {
			return true
		}

		for _, v := range sec.Fields {
			switch val := v.(type) {
			case nil:
			case string:
				if strings.TrimSpace(val) != "" {
					return true
				}
			case []interface{}:
				if len(val) > 0 {
					return true
				}
			default:
				return true
			}
		}
	}

	return false
}

func (a *App) appSubmitSections(ctx context.Context, user model.User, app *model.WorkspaceApp, level int) (map[string]*appSubmitSection, *model.AppError) {
	reachable := make([]model.WorkspaceAppSection, 0, len(app.Sections))
	for _, s := range app.Sections {
		if s.PermLevel <= level {
			reachable = append(reachable, s)
		}
	}

	if _, incomplete := a.sectionsForUser(ctx, &user, app, reachable); incomplete {
		return nil, model.NewAppError("workspace.app_submit_incomplete_access", http.StatusForbidden)
	}

	optionName := a.appOptionNames(ctx)
	sections := make(map[string]*appSubmitSection, len(reachable))
	for _, s := range sectionsWithWorkspace(app, reachable) {
		sections[s.ID] = newAppSubmitSection(s, a.restrictedFieldsFor(user, s.WorkspaceID, s.TableID), a.unseenLinkFields(ctx, user, s))
		sections[s.ID].optionName = optionName
	}

	return sections, nil
}

// appOptionNames reads select options by their id, each once a submission.
func (a *App) appOptionNames(ctx context.Context) func(linkedID, id string) (string, bool) {
	seen := map[string]string{}

	return func(linkedID, id string) (string, bool) {
		key := linkedID + "/" + id
		if name, ok := seen[key]; ok {
			return name, true
		}

		options, err := a.Store.Workspace.GetSingleSelectOptions(ctx, linkedID, []string{id})
		if err != nil || options[id] == nil {
			return "", false
		}

		seen[key] = options[id].Name
		return seen[key], true
	}
}

// A field the submitter may only read, or not see, is neither taken from them
// nor required of them, and neither is a link to a table they do not see.
// What the server works out is still written there.
func newAppSubmitSection(s model.WorkspaceAppSection, restricted map[string]string, unseen map[string]bool) *appSubmitSection {
	section := &appSubmitSection{
		WorkspaceAppSection: s,
		allowed:             map[string]bool{"name": true},
		fieldTypes:          make(map[string]string, len(s.Fields)),
		fileFieldIDs:        map[string]string{},
		restricted:          restricted,
		unseen:              unseen,
		linkFields:          map[string]string{},
		singleLinks:         map[string]bool{},
	}

	for _, f := range s.Fields {
		section.fieldTypes[f.HeaderName] = f.FieldType
		if _, limited := restricted[f.HeaderName]; f.Visible && !limited && !unseen[f.HeaderName] {
			section.allowed[f.HeaderName] = true
			if f.Required {
				section.required = append(section.required, f)
			}

			if f.FieldType == "file" {
				section.fileFieldIDs[f.HeaderName] = f.WorkspaceFieldID
			}
		}
		// Tracked even when hidden: the link to the parent row is filled in.
		// A single_link field still uses the junction table.
		if isAppLinkField(f) {
			section.linkFields[f.HeaderName] = f.ParentTableID
			section.singleLinks[f.HeaderName] = f.SingleSelect
		}

		if f.FieldType == "calculations" && !model.IsServerKeptColumn(f.HeaderName) {
			section.allowed[f.HeaderName] = true
		}
	}

	for _, rule := range s.AggregationRules {
		if !model.IsServerKeptColumn(rule.TargetField) {
			section.allowed[rule.TargetField] = true
		}
	}

	return section
}

// appParentTables gives the tables exactly one form section of the
// submission adds a row to: a repeating row's link to one of them can only
// mean that row.
func appParentTables(submitted []model.AppSectionSubmit, sections map[string]*appSubmitSection) map[string]bool {
	forms := map[string]map[string]bool{}
	for _, sec := range submitted {
		if s, ok := sections[sec.SectionID]; ok && s.SectionType == "form" {
			if forms[s.TableID] == nil {
				forms[s.TableID] = map[string]bool{}
			}

			forms[s.TableID][s.ID] = true
		}
	}

	tables := map[string]bool{}
	for tableID, ids := range forms {
		tables[tableID] = len(ids) == 1
	}

	return tables
}

// markLinesParents marks the sections of lines whose parent table a form
// section of the submission adds a row to.
func markLinesParents(submitted []model.AppSectionSubmit, sections map[string]*appSubmitSection) {
	forms := map[string]bool{}
	for _, sec := range submitted {
		if s, ok := sections[sec.SectionID]; ok && s.SectionType == "form" {
			forms[s.TableID] = true
		}
	}

	for _, s := range sections {
		s.linesParent = s.LinesOfTableID != "" && forms[s.LinesOfTableID]
	}
}

// fillsParentLink answers whether col is the link of a repeating row that the
// server fills in with the row a form creates in the linked table, or, for a
// line, with the row of its parent table's form.
func (s *appSubmitSection) fillsParentLink(col string, parentTables map[string]bool) bool {
	if s.linesParent {
		return s.SectionType == "repeating" && col == s.LinesLinkField
	}

	linkedTableID, isLink := s.linkFields[col]
	_, limited := s.restricted[col]

	return s.SectionType == "repeating" && isLink && parentTables[linkedTableID] && !limited
}

// checkAppSubmission refuses a submission the user may not make, before
// anything is written.
func (a *App) checkAppSubmission(ctx context.Context, user model.User, app *model.WorkspaceApp, sections map[string]*appSubmitSection, req model.AppSubmitRequest) ([]*appSubmitRow, *model.AppError) {
	repeating := map[string]int{}
	canCreate := map[string]bool{}
	limitsByWorkspace := map[string]map[string][]string{}
	sentFiles := map[string]bool{}
	parentTables := appParentTables(req.Sections, sections)
	markLinesParents(req.Sections, sections)

	rows := make([]*appSubmitRow, 0, len(req.Sections))
	for _, sec := range req.Sections {
		section, ok := sections[sec.SectionID]
		if !ok {
			return nil, model.NewAppError("workspace.app_submit_invalid", http.StatusBadRequest)
		}

		if !a.canUseAppWorkspace(user, section.WorkspaceID) {
			return nil, model.NewAppError("workspace.forbidden", http.StatusForbidden)
		}

		fields := maps.Clone(sec.Fields)
		maps.DeleteFunc(fields, func(col string, _ interface{}) bool { return section.fillsParentLink(col, parentTables) })

		row := &appSubmitRow{section: section, fields: fields}
		if row.fields == nil {
			row.fields = map[string]interface{}{}
		}

		if section.SectionType == "list" {
			if !a.canReadTable(ctx, user, section.WorkspaceID, section.TableID) {
				return nil, model.NewAppError("workspace.forbidden", http.StatusForbidden)
			}

			row.picked = sec.LinkedItems
			rows = append(rows, row)
			continue
		}

		answers := section.answers(row.fields, nil)
		fetched, appErr := a.fetchRestrictedValues(ctx, user, section, answers)
		if appErr != nil {
			return nil, appErr
		}

		if len(fetched) > 0 {
			answers = section.answers(row.fields, fetched)
		}

		row.fields = answers
		a.fillHiddenDefaults(user, section, row.fields)

		limits, ok := limitsByWorkspace[section.WorkspaceID]
		if !ok {
			var appErr *model.AppError
			if limits, appErr = a.appRecordLimits(user, section.WorkspaceID); appErr != nil {
				return nil, appErr
			}

			limitsByWorkspace[section.WorkspaceID] = limits
		}

		for col, linkedTableID := range section.linkFields {
			ids := linkIDs(row.fields[col])
			if section.singleLinks[col] && len(ids) > 1 {
				return nil, model.NewAppError("request.invalid", http.StatusBadRequest)
			}

			allowed := limits[linkedTableID]
			if len(allowed) == 0 {
				continue
			}

			for _, id := range ids {
				if !slices.Contains(allowed, id) {
					return nil, model.NewAppError("workspace.record_not_allowed", http.StatusForbidden)
				}
			}
		}

		if status, _ := row.fields["status"].(string); status != "" && section.allowed["status"] {
			allowed, locks := a.statusMoveAllowed(user, section.WorkspaceID, section.TableID, "", status)
			if !allowed {
				return nil, model.NewAppError("workspace.status_move_not_allowed", http.StatusForbidden)
			}

			row.locks = locks
		}

		if !section.AllowCreate {
			return nil, model.NewAppError("workspace.app_submit_create_disabled", http.StatusForbidden)
		}

		allowed, checked := canCreate[section.ID]
		if !checked {
			allowed = a.canCreateInAppSection(ctx, user, section.WorkspaceID, section.TableID)
			canCreate[section.ID] = allowed
		}

		if !allowed {
			return nil, model.NewAppError("workspace.forbidden", http.StatusForbidden)
		}

		for _, f := range section.required {
			if section.fillsParentLink(f.HeaderName, parentTables) {
				continue
			}
			// Evaluated against the submission, so a client cannot skip a
			// requirement by lying about the trigger field's value.
			if requiredFieldMissing(f.VisibilityRule, section.ruleInput(row.fields), f.HeaderName) {
				return nil, model.NewAppError("workspace.app_submit_required_field", http.StatusBadRequest)
			}
		}

		if appErr := a.checkAppRowValues(ctx, user, section, row.fields); appErr != nil {
			return nil, appErr
		}

		if section.SectionType == "repeating" {
			repeating[section.ID]++
			if repeating[section.ID] > maxRepeatingRows {
				return nil, model.NewAppError("workspace.app_submit_too_many_rows", http.StatusBadRequest)
			}
		}

		if len(section.fileFieldIDs) > 0 {
			storageID, err := a.primaryStorageID()
			if err != nil {
				tlog.Errorw("Failed to get primary storage", "app_id", app.ID, "error", err)
				return nil, model.NewAppError("workspace.app_submit_failed", http.StatusInternalServerError)
			}

			files, appErr := a.appRowFiles(ctx, storageID, app.ID, user.ID, row.fields, section.fileFieldIDs, sentFiles)
			if appErr != nil {
				return nil, appErr
			}

			row.files = files
		}

		rows = append(rows, row)
	}

	return rows, nil
}

// checkAppRowValues refuses an answer its table's field would not take,
// checked as a form's answer is.
func (a *App) checkAppRowValues(ctx context.Context, user model.User, section *appSubmitSection, fields map[string]interface{}) *model.AppError {
	meta, err := a.Store.Workspace.GetTableHeaderMeta(section.TableID)
	if err != nil {
		tlog.Errorw("Failed to load the fields of an app section's table", "section_id", section.ID, "table_id", section.TableID, "error", err)
		return model.NewAppError("workspace.app_submit_failed", http.StatusInternalServerError)
	}

	linkTables := map[string]bool{}
	tables, appErr := a.appMasterLinkTables(ctx, user, []model.WorkspaceAppSection{section.WorkspaceAppSection})
	if appErr != nil {
		return appErr
	}

	for _, t := range tables {
		linkTables[t.ID] = true
	}

	scratch := model.FormTask{Values: map[string]any{}, Links: map[string][]string{}, Selects: map[string]string{}}
	for name, value := range fields {
		if !section.allowed[name] || section.fileFieldIDs[name] != "" || section.fieldTypes[name] == "calculations" {
			continue
		}
		// A field the table no longer has is refused by the insert itself.
		field := model.WorkspaceFormField{HeaderName: name}
		if !meta.DescribeFormField(section.TableID, &field) {
			continue
		}

		if appErr := a.setFormValue(ctx, section.WorkspaceID, field, value, linkTables, &scratch); appErr != nil {
			return appErr
		}
	}

	return nil
}

// answers keeps what the submitter may answer and the app shows them, with
// the values the server fetched for them. A calculation is never taken from
// the client: it is worked out from the shown answers, as the app shows it.
func (s *appSubmitSection) answers(sent, fetched map[string]interface{}) map[string]interface{} {
	answers := make(map[string]interface{}, len(sent)+len(fetched))
	for name, value := range sent {
		if _, limited := s.restricted[name]; !limited && !s.unseen[name] && s.fieldTypes[name] != "calculations" {
			answers[name] = value
		}
	}

	maps.Copy(answers, fetched)

	shown := appFieldShown(s.Fields, s.ruleInput(answers))

	kept := make(map[string]interface{}, len(answers))
	for name, value := range answers {
		if shown(name) {
			kept[name] = value
		}
	}

	for _, f := range s.Fields {
		if f.FieldType != "calculations" || !s.allowed[f.HeaderName] || !shown(f.HeaderName) {
			continue
		}

		if value, ok := appCalculation(f.Formula, s.Fields, s.calculationInput(kept)); ok {
			kept[f.HeaderName] = value
		}
	}

	return kept
}

// calculationInput is the answers as a calculation reads them, the same as
// the grid does from the saved row: a number as its column stores it and a
// select field by its option's name.
func (s *appSubmitSection) calculationInput(answers map[string]interface{}) map[string]interface{} {
	input := maps.Clone(answers)
	for _, f := range s.Fields {
		value, answered := input[f.HeaderName]
		if !answered {
			continue
		}

		switch f.FieldType {
		case "number", "decimal":
			if stored, ok := storedNumber(value, f.FieldType); ok {
				input[f.HeaderName] = stored
			}
		case "single select":
			s.readOptionName(input, f)
		}
	}

	return input
}

// ruleInput is the answers as a field rule reads them: a select field by its
// option's name, as the app page and the builder's picker do.
func (s *appSubmitSection) ruleInput(answers map[string]interface{}) map[string]interface{} {
	input := maps.Clone(answers)
	for _, f := range s.Fields {
		if f.FieldType == "single select" {
			s.readOptionName(input, f)
		}
	}

	return input
}

func (s *appSubmitSection) readOptionName(input map[string]interface{}, f model.WorkspaceAppSectionField) {
	if s.optionName == nil {
		return
	}

	if id, _ := input[f.HeaderName].(string); id != "" {
		if name, ok := s.optionName(f.LinkedID, id); ok {
			input[f.HeaderName] = name
		}
	}
}

// storedNumber is value as its column keeps it: a number field has no
// decimals and a decimal field two, rounded half away from zero.
func storedNumber(value interface{}, fieldType string) (string, bool) {
	var text string
	switch v := value.(type) {
	case string:
		text = strings.TrimSpace(v)
	case float64:
		text = strconv.FormatFloat(v, 'f', -1, 64)
	default:
		return "", false
	}

	places := 2
	if fieldType == "number" {
		places = 0
	}

	if alreadyStored(text, places) {
		return text, true
	}

	r, ok := new(big.Rat).SetString(text)
	if !ok {
		return "", false
	}

	return r.FloatString(places), true
}

// alreadyStored is whether text is a plain number with exactly places
// decimals, which storing leaves as it is. A column read back from the
// database is, so a table's rows need not each be worked out as a fraction.
func alreadyStored(text string, places int) bool {
	whole, fraction, hasPoint := strings.Cut(text, ".")
	if hasPoint != (places > 0) || len(fraction) != places || whole == "" {
		return false
	}

	if len(whole) > 1 && whole[0] == '0' {
		return false
	}

	for _, part := range []string{whole, fraction} {
		for i := 0; i < len(part); i++ {
			if part[i] < '0' || part[i] > '9' {
				return false
			}
		}
	}

	return true
}

// fillHiddenDefaults gives a date field the page hides its default: the app
// page fills a shown one itself, and its user may clear it.
func (a *App) fillHiddenDefaults(user model.User, section *appSubmitSection, answers map[string]interface{}) {
	for _, f := range section.Fields {
		if f.Visible || f.DefaultValue != model.AppFieldDefaultToday || (f.FieldType != "date" && f.FieldType != "default_date") {
			continue
		}

		if v, _ := answers[f.HeaderName].(string); v != "" {
			continue
		}

		loc, err := time.LoadLocation(a.resolveUserTimezone(user.ID))
		if err != nil {
			loc = time.UTC
		}

		answers[f.HeaderName] = time.Now().In(loc).Format("2006-01-02")
		section.allowed[f.HeaderName] = true
	}
}

// fetchRestrictedValues fetches the value of each fetch-from field the role
// restricts, or the fill page hides, from the record the submitter picked, as
// the app showed it them: they could not type it, so the server copies it. A column the role hides
// in the linked table, or a record outside the rows it shows, gives nothing.
func (a *App) fetchRestrictedValues(ctx context.Context, user model.User, section *appSubmitSection, answers map[string]interface{}) (map[string]interface{}, *model.AppError) {
	fetched := map[string]interface{}{}
	for _, f := range section.Fields {
		if f.FetchFromField == "" || f.FetchFromCol == "" || model.IsServerKeptColumn(f.HeaderName) {
			continue
		}

		if _, limited := section.restricted[f.HeaderName]; !limited && f.Visible {
			continue
		}

		linkedTableID, isLink := section.linkFields[f.FetchFromField]
		ids := linkIDs(answers[f.FetchFromField])
		if !isLink || !section.allowed[f.FetchFromField] || len(ids) == 0 {
			continue
		}

		value, appErr := a.appFetchedValue(ctx, user, section.WorkspaceID, linkedTableID, ids[len(ids)-1], f.FetchFromCol)
		if appErr != nil {
			return nil, appErr
		}

		if value != "" {
			fetched[f.HeaderName] = value
			section.allowed[f.HeaderName] = true
		}
	}

	return fetched, nil
}

func (a *App) appFetchedValue(ctx context.Context, user model.User, workspaceID, tableID, recordID, col string) (string, *model.AppError) {
	if !a.canReadTable(ctx, user, workspaceID, tableID) || a.hiddenFieldsFor(user, workspaceID, tableID)[col] {
		return "", nil
	}

	tableName, err := a.Store.Workspace.GetTableName(tableID)
	if err != nil {
		tlog.Errorw("Failed to get the table an app field fetches from", "table_id", tableID, "error", err)
		return "", model.NewAppError("workspace.app_submit_failed", http.StatusInternalServerError)
	}

	filter := model.SQLFilter{SQL: "main.id = ?", Args: []any{recordID}}.And(a.rowScope(user, workspaceID, tableID))
	records, err := a.Store.Workspace.GetTableRowsFiltered(ctx, tableName, filter)
	if err != nil {
		tlog.Errorw("Failed to read the record an app field fetches from", "table_id", tableID, "error", err)
		return "", model.NewAppError("workspace.app_submit_failed", http.StatusInternalServerError)
	}

	if len(records) == 0 || records[0][col] == nil {
		return "", nil
	}

	return fmt.Sprint(records[0][col]), nil
}

// appFieldShown answers whether a field's visibility rule shows it. A rule
// watching a hidden field sees it empty, as the app shows it.
func appFieldShown(fields []model.WorkspaceAppSectionField, answers map[string]interface{}) func(name string) bool {
	rules := make(map[string]*model.AppVisibilityRule, len(fields))
	for _, f := range fields {
		if f.VisibilityRule != nil {
			rules[f.HeaderName] = f.VisibilityRule
		}
	}

	const (
		checking = iota + 1
		shown
		hidden
	)

	state := make(map[string]int, len(rules))

	var isShown func(name string) bool
	isShown = func(name string) bool {
		rule := rules[name]
		if rule == nil {
			return true
		}

		switch state[name] {
		case shown:
			return true
		case hidden, checking:
			return false
		}

		state[name] = checking
		seen := map[string]interface{}{}
		for _, trigger := range ruleTriggers(rule) {
			if isShown(trigger) {
				seen[trigger] = answers[trigger]
			}
		}

		state[name] = hidden
		if visibilityRuleMet(rule, seen) {
			state[name] = shown
		}

		return state[name] == shown
	}

	return isShown
}

func ruleTriggers(rule *model.AppVisibilityRule) []string {
	if len(rule.Conditions) == 0 {
		return []string{rule.TriggerField}
	}

	triggers := make([]string, 0, len(rule.Conditions))
	for _, c := range rule.Conditions {
		triggers = append(triggers, c.TriggerField)
	}

	return triggers
}

func (a *App) appRecordLimits(user model.User, workspaceID string) (map[string][]string, *model.AppError) {
	in := a.buildAccessInput(user, workspaceID)
	if in.Unread {
		return nil, model.NewAppError("workspace.app_submit_failed", http.StatusInternalServerError)
	}

	return a.resolveAccess(in).RecordLimits(), nil
}

// appSessionWrite works out the rows a checked submission adds: their
// totals, numbers, names and links to the row they belong to.
func (a *App) appSessionWrite(ctx context.Context, user model.User, app *model.WorkspaceApp, rows []*appSubmitRow) (model.AppSessionWrite, *model.AppError) {
	now := time.Now().Unix()
	write := model.AppSessionWrite{
		Session: model.WorkspaceAppSession{ID: model.NewID(), AppID: app.ID, SubmittedBy: user.ID, SubmittedAt: now},
	}

	if info, err := json.Marshal(map[string]interface{}{
		"id": user.ID, "name": user.Name, "lastname": user.LastName, "photo": user.Photo,
	}); err == nil {
		write.Session.SubmitterInfo = info
	}

	aggregateAppTotals(rows)

	var forms []*appSubmitRow
	seenForm := map[string]bool{}
	for _, row := range rows {
		if row.section.SectionType != "form" || seenForm[row.section.ID] {
			continue
		}

		seenForm[row.section.ID] = true
		forms = append(forms, row)
	}

	// A Name may come from another section's Name that is itself filled,
	// so the rows are named twice: the second pass sees the first's names.
	for range 2 {
		for _, row := range rows {
			if row.section.SectionType == "list" {
				continue
			}

			if appErr := a.fillAppRowName(ctx, user, row, rows); appErr != nil {
				return write, appErr
			}
		}
	}

	for _, row := range forms {
		number := appRowNumber(row)

		rowWrite, appErr := a.appRowWrite(user, row, now)
		if appErr != nil {
			return write, appErr
		}

		if number != nil {
			// The grid shows name as the record title.
			_, named := rowWrite.Values["name"]
			number.Name = !named && row.section.allowed["name"]
			rowWrite.AutoNumber = number
		}

		write.Rows = append(write.Rows, rowWrite)
		write.Submissions = append(write.Submissions, appSubmission(write.Session, row.section.ID, rowWrite.ID, ""))
	}

	added := slices.Clone(forms)

	formRows := map[string][]string{}
	for _, row := range forms {
		formRows[row.section.TableID] = append(formRows[row.section.TableID], row.id)
	}

	parentTables := map[string]bool{}
	for tableID, ids := range formRows {
		parentTables[tableID] = len(ids) == 1
	}

	var parentID string
	if len(forms) == 1 {
		parentID = forms[0].id
	}

	for _, row := range rows {
		if row.section.SectionType != "repeating" {
			continue
		}

		rowWrite, appErr := a.appRowWrite(user, row, now)
		if appErr != nil {
			return write, appErr
		}

		parent := parentID
		if row.section.linesParent {
			i := slices.IndexFunc(forms, func(f *appSubmitRow) bool { return f.section.TableID == row.section.LinesOfTableID })
			parent = forms[i].id
		}

		// The client can't submit this link: the parent row doesn't exist
		// until this request creates it.
		for _, col := range slices.Sorted(maps.Keys(row.section.linkFields)) {
			if !row.section.fillsParentLink(col, parentTables) {
				continue
			}

			linked := parent
			if !row.section.linesParent {
				linked = formRows[row.section.linkFields[col]][0]
			}

			rowWrite.Links[col] = []string{linked}
			if parent == "" {
				parent = linked
			}
		}

		write.Rows = append(write.Rows, rowWrite)
		write.Submissions = append(write.Submissions, appSubmission(write.Session, row.section.ID, rowWrite.ID, parent))
		added = append(added, row)
	}

	for _, row := range rows {
		links, appErr := a.appSubmissionLinks(ctx, user, write.Session, row)
		if appErr != nil {
			return write, appErr
		}

		write.Links = append(write.Links, links...)
	}

	return write, a.linkListPicks(&write, added)
}

// linkListPicks writes the records the list sections picked into the link
// that points at the list's table, on the rows the submission adds: its
// forms' rows, or its repeating rows when it has no form. A table with no
// such link or with several keeps the picks in the submission only, and so
// does a link the submitter may not edit, one they filled themselves, or a
// single link given more than one record.
func (a *App) linkListPicks(write *model.AppSessionWrite, added []*appSubmitRow) *model.AppError {
	picked := map[string][]string{}
	for _, link := range write.Links {
		if !slices.Contains(picked[link.TableID], link.RecordID) {
			picked[link.TableID] = append(picked[link.TableID], link.RecordID)
		}
	}

	if len(picked) == 0 {
		return nil
	}

	kind := "repeating"
	if slices.ContainsFunc(added, func(r *appSubmitRow) bool { return r.section.SectionType == "form" }) {
		kind = "form"
	}

	metas := map[string]*model.TableHeaderMeta{}
	for i, row := range added {
		if row.section.SectionType != kind {
			continue
		}

		meta, ok := metas[row.section.TableID]
		if !ok {
			var err error
			if meta, err = a.Store.Workspace.GetTableHeaderMeta(row.section.TableID); err != nil {
				tlog.Errorw("Failed to load the links of an app section's table", "section_id", row.section.ID, "table_id", row.section.TableID, "error", err)
				return model.NewAppError("workspace.app_submit_failed", http.StatusInternalServerError)
			}

			metas[row.section.TableID] = meta
		}

		links := write.Rows[i].Links
		for tableID, ids := range picked {
			col := onlyLinkTo(meta, tableID)
			_, limited := row.section.restricted[col]
			if col == "" || limited || len(links[col]) > 0 || meta.SingleLinkFields[col] && len(ids) > 1 {
				continue
			}

			links[col] = slices.Clone(ids)
		}
	}

	return nil
}

// onlyLinkTo is the table's one link field to the table, or "" when it has
// none or several.
func onlyLinkTo(meta *model.TableHeaderMeta, tableID string) string {
	found := ""
	for col, link := range meta.Links {
		if meta.LinkedTables[link].ParentTableID != tableID || meta.Fields[col].FieldType != "link" {
			continue
		}

		if found != "" {
			return ""
		}

		found = col
	}

	return found
}

// The client's total is only a preview; it is worked out again here.
func aggregateAppTotals(rows []*appSubmitRow) {
	for _, row := range rows {
		for _, rule := range row.section.AggregationRules {
			var values []float64
			for _, src := range rows {
				if src.section.ID == rule.SourceSectionID {
					values = append(values, toFloatValue(src.fields[rule.SourceField]))
				}
			}

			total := math.Round(reduceAggregateValues(rule.Op, values)*100) / 100
			row.fields[rule.TargetField] = strconv.FormatFloat(total, 'f', -1, 64)
		}
	}
}

// appRowNumber is how the store numbers the row, which it does inside the
// submission's transaction.
func appRowNumber(row *appSubmitRow) *model.AppAutoNumber {
	section := row.section
	if !section.AutoNumberEnabled || section.AutoNumberField == "" || model.IsServerKeptColumn(section.AutoNumberField) {
		return nil
	}

	padding := section.AutoNumberPadding
	if padding <= 0 {
		padding = 4
	}

	section.allowed[section.AutoNumberField] = true

	return &model.AppAutoNumber{Field: section.AutoNumberField, Prefix: section.AutoNumberPrefix, Padding: padding}
}

// fillAppRowName names a row from the field the builder chose: the row's own
// field when it names the row's own section, else the field of that section's
// row. A picked record gives its name, as the grid shows the link.
func (a *App) fillAppRowName(ctx context.Context, user model.User, row *appSubmitRow, rows []*appSubmitRow) *model.AppError {
	section := row.section
	if section.NameFillSectionID == "" || section.NameFillField == "" {
		return nil
	}

	if name, _ := row.fields["name"].(string); name != "" {
		return nil
	}

	src := row
	if section.NameFillSectionID != section.ID {
		i := slices.IndexFunc(rows, func(r *appSubmitRow) bool { return r.section.ID == section.NameFillSectionID })
		if i < 0 {
			return nil
		}

		src = rows[i]
	}

	value := src.fields[section.NameFillField]
	name := nameFillDisplayValue(value)
	if linkedTableID, isLink := src.section.linkFields[section.NameFillField]; isLink {
		if ids := linkIDs(value); len(ids) > 0 {
			var appErr *model.AppError
			if name, appErr = a.appFetchedValue(ctx, user, src.section.WorkspaceID, linkedTableID, ids[len(ids)-1], "name"); appErr != nil {
				return appErr
			}
		}
	}

	if name != "" {
		row.fields["name"] = name
	}

	return nil
}

func (a *App) appRowWrite(user model.User, row *appSubmitRow, now int64) (model.AppRowWrite, *model.AppError) {
	section := row.section
	tableName, err := a.Store.Workspace.GetTableName(section.TableID)
	if err != nil {
		tlog.Errorw("Failed to get the table of an app section", "section_id", section.ID, "table_id", section.TableID, "error", err)
		return model.AppRowWrite{}, model.NewAppError("workspace.app_submit_failed", http.StatusInternalServerError)
	}

	row.id = model.NewID()
	write := model.AppRowWrite{
		ID:          row.id,
		WorkspaceID: section.WorkspaceID,
		TableID:     section.TableID,
		TableName:   tableName,
		CreatedAt:   now,
		Values:      map[string]any{"created_by": user.ID},
		Links:       map[string][]string{},
	}

	for col, val := range row.fields {
		if !section.allowed[col] || section.fileFieldIDs[col] != "" || col == "parent_task_id" || col == "created_by" {
			continue
		}

		if _, isLink := section.linkFields[col]; isLink {
			if ids := linkIDs(val); len(ids) > 0 {
				write.Links[col] = ids
			}

			continue
		}
		// Integer and date columns refuse '' and want NULL, and an answer of
		// spaces is no answer.
		if s, ok := val.(string); ok && strings.TrimSpace(s) == "" {
			continue
		}
		// start_date and due_date are columns of every task, not workspace
		// fields, so their type is not among the section's.
		fieldType := section.fieldTypes[col]
		if col == "start_date" || col == "due_date" {
			fieldType = "default_date"
		}

		if v := coerceFieldValue(fieldType, val); v != nil {
			write.Values[col] = v
		}
	}

	// Locked so a later Grid edit can't diverge from what the submission
	// recorded; fields outside this section stay editable. The status stays
	// editable, as a status move's lock leaves it, so the row keeps moving
	// through the workflow.
	for col := range section.allowed {
		if col == "status" {
			continue
		}

		write.LockFields = append(write.LockFields, col)
	}

	slices.Sort(write.LockFields)

	for _, f := range row.files {
		f.WorkspaceID = section.WorkspaceID
		f.TableID = section.TableID
		f.TaskID = write.ID
		f.CreatedAt = now
		f.UpdatedAt = now
		write.Attachments = append(write.Attachments, f)
	}

	return write, nil
}

func linkIDs(val interface{}) []string {
	raw, _ := val.(string)

	var ids []string
	for _, id := range strings.Split(raw, ",") {
		if id = strings.TrimSpace(id); id != "" {
			ids = append(ids, id)
		}
	}

	return ids
}

func appSubmission(session model.WorkspaceAppSession, sectionID, taskID, parentTaskID string) model.WorkspaceAppSubmission {
	return model.WorkspaceAppSubmission{
		ID:           model.NewID(),
		SessionID:    session.ID,
		AppID:        session.AppID,
		SectionID:    sectionID,
		TaskID:       taskID,
		ParentTaskID: parentTaskID,
		SubmittedBy:  session.SubmittedBy,
		SubmittedAt:  session.SubmittedAt,
	}
}

const maxPickedRecords = 200

// A picked record the user may not see in Grid, or one that is gone, is left
// out.
func (a *App) appSubmissionLinks(ctx context.Context, user model.User, session model.WorkspaceAppSession, row *appSubmitRow) ([]model.WorkspaceAppSubmissionLink, *model.AppError) {
	if len(row.picked) == 0 {
		return nil, nil
	}

	section := row.section
	tableName, err := a.Store.Workspace.GetTableName(section.TableID)
	if err != nil {
		tlog.Errorw("Failed to get the table of an app list section", "section_id", section.ID, "error", err)
		return nil, model.NewAppError("workspace.app_submit_failed", http.StatusInternalServerError)
	}

	picked := row.picked[:min(len(row.picked), maxPickedRecords)]
	visible, err := a.Store.Workspace.RowsMatching(ctx, tableName, picked, a.rowScope(user, section.WorkspaceID, section.TableID))
	if err != nil {
		tlog.Errorw("Failed to check the records an app list section picked", "section_id", section.ID, "error", err)
		return nil, model.NewAppError("workspace.app_submit_failed", http.StatusInternalServerError)
	}

	var links []model.WorkspaceAppSubmissionLink
	for _, recordID := range picked {
		if !visible[recordID] {
			continue
		}

		links = append(links, model.WorkspaceAppSubmissionLink{
			ID:          model.NewID(),
			SessionID:   session.ID,
			AppID:       session.AppID,
			SectionID:   section.ID,
			WorkspaceID: section.WorkspaceID,
			TableID:     section.TableID,
			RecordID:    recordID,
			CreatedAt:   session.SubmittedAt,
		})
	}

	return links, nil
}

// recordAppSubmission writes the submission in one transaction. Files cannot
// be part of it, so they are moved first and moved back when it fails.
func (a *App) recordAppSubmission(ctx context.Context, user model.User, app *model.WorkspaceApp, write model.AppSessionWrite) *model.AppError {
	var files []model.WorkspaceAttachment
	for _, row := range write.Rows {
		files = append(files, row.Attachments...)
	}

	if err := a.promoteAppFiles(ctx, app.ID, files); err != nil {
		tlog.Errorw("Failed to move an app's uploaded files to their rows", "app_id", app.ID, "error", err)
		return model.NewAppError("workspace.app_submit_failed", http.StatusInternalServerError)
	}

	err := a.Store.Workspace.CreateAppSession(ctx, write)
	if err != nil {
		a.demoteAppFiles(ctx, app.ID, files)
	}

	switch {
	case errors.Is(err, model.ErrLinkTargetMissing), errors.Is(err, model.ErrValueRejected):
		return model.NewAppError("request.invalid", http.StatusBadRequest)
	case errors.Is(err, model.ErrDocumentClosed):
		return model.NewAppError("workspace.document_closed", http.StatusConflict)
	case err != nil:
		tlog.Errorw("Failed to record an app submission", "app_id", app.ID, "error", err)
		return model.NewAppError("workspace.app_submit_failed", http.StatusInternalServerError)
	}

	a.dropPendingAppFiles(ctx, app.ID, files)

	for _, row := range write.Rows {
		a.publishTaskRow(ctx, "task_created", row.WorkspaceID, row.TableID, row.ID)

		name, _ := row.Values["name"].(string)
		assignee, _ := row.Values["assignee"].(string)
		// The submission is saved, so a failed announcement must not report it
		// as failed and invite a second one.
		_ = a.announceTaskCreated(row.WorkspaceID, row.TableID, row.ID, name, assignee, user)
	}

	go a.createProjectNotification(app.WorkspaceID, user, model.NOTIFICATION_APP_SUBMISSION, map[string]interface{}{
		"userID":        app.CreatedBy,
		"appID":         app.ID,
		"appName":       app.Name,
		"sessionID":     write.Session.ID,
		"submitterName": user.Name + " " + user.LastName,
	})

	return nil
}
