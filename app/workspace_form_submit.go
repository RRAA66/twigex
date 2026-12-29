// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package app

import (
	"context"
	"database/sql"
	"errors"
	"maps"
	"math"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/twigex/twigex/model"
	"github.com/twigex/twigex/tlog"
)

const (
	maxLinkedItemsPage  = 50
	submissionsPageSize = 50
)

func (a *App) GetPublicForm(ctx context.Context, token string, user *model.User) (*model.PublicForm, *model.AppError) {
	ctx, cancel := a.dbCtx(ctx)
	defer cancel()

	form, appErr := a.getFormByToken(ctx, token, user)
	if appErr != nil {
		return nil, appErr
	}

	// A hidden field's default is answered on the server, so it is not shown,
	// unless a shown calculation reads it and is worked out on the page.
	read := calculatedFields(form.Fields)
	fields := slices.Clone(form.Fields)
	for i, f := range fields {
		if !f.Visible && (!read[f.HeaderName] || !presetsDefault(f)) {
			fields[i].DefaultValue = ""
		}
	}

	fields = formFieldsFor(fields, a.withKeptFields(ctx, form.TableID, a.restrictedFieldsFor(*user, form.WorkspaceID, form.TableID)))
	a.nameFormDefaults(ctx, *user, form.WorkspaceID, fields)

	public := model.PublicForm{
		WorkspaceFormWithFields: *form,
		LinkTables:              []model.FormLinkTable{},
		CanSubmit:               a.canSubmitForm(*user, form),
	}
	public.Fields = fields

	if formShows(form, isMasterLinkField) {
		tables, appErr := a.formLinkTables(ctx, *user, form)
		if appErr != nil {
			return nil, appErr
		}

		public.LinkTables = tables
	}

	if form.AfterSubmit == model.FormAfterSubmitGrid {
		viewID, err := a.Store.Workspace.GetMainViewByTableID(form.WorkspaceID, form.TableID)
		if err != nil {
			tlog.Errorw("Failed to retrieve the grid a form opens", "form_id", form.ID, "error", err)
			return nil, model.NewAppError("workspace.form_get_failed", http.StatusInternalServerError)
		}

		public.GridViewID = viewID
	}

	return &public, nil
}

// Only the tables of its workspace the user may see.
func (a *App) formLinkTables(ctx context.Context, user model.User, form *model.WorkspaceFormWithFields) ([]model.FormLinkTable, *model.AppError) {
	tables, appErr := a.formLinkableTables(ctx, form)
	if appErr != nil {
		return nil, appErr
	}

	return a.visibleLinkTables(user, form, tables), nil
}

func (a *App) formLinkableTables(ctx context.Context, form *model.WorkspaceFormWithFields) ([]model.FormLinkTable, *model.AppError) {
	tables, err := a.Store.Workspace.GetLinkableTables(ctx, form.WorkspaceID, form.TableID)
	if err != nil {
		tlog.Errorw("Failed to retrieve tables for a form",
			"form_id", form.ID,
			"error", err,
		)
		return nil, model.NewAppError("workspace.form_get_failed", http.StatusInternalServerError)
	}

	return tables, nil
}

func (a *App) visibleLinkTables(user model.User, form *model.WorkspaceFormWithFields, tables []model.FormLinkTable) []model.FormLinkTable {
	candidates := make([]model.WorkspaceTable, 0, len(tables))
	for _, t := range tables {
		candidates = append(candidates, model.WorkspaceTable{ID: t.ID})
	}

	visible := map[string]bool{}
	for _, t := range a.resolveAccess(a.buildAccessInput(user, form.WorkspaceID)).VisibleTables(candidates) {
		visible[t.ID] = true
	}

	return slices.DeleteFunc(slices.Clone(tables), func(t model.FormLinkTable) bool { return !visible[t.ID] })
}

func (a *App) GetPublicLinkedItems(ctx context.Context, token, tableID, search string, page, limit int, user *model.User) (*model.LinkedItemsResponse, *model.AppError) {
	if limit <= 0 || limit > maxLinkedItemsPage {
		limit = maxLinkedItemsPage
	}

	if page < 1 {
		page = 1
	}

	ctx, cancel := a.dbCtx(ctx)
	defer cancel()

	form, appErr := a.getFormByToken(ctx, token, user)
	if appErr != nil {
		return nil, appErr
	}

	hidden := hiddenOnly(a.restrictedFieldsFor(*user, form.WorkspaceID, form.TableID))
	i := slices.IndexFunc(form.Fields, func(f model.WorkspaceFormField) bool {
		return f.Visible && !hidden[f.HeaderName] && f.LinkedID != "" && pickedTable(f) == tableID
	})
	if i == -1 {
		return nil, model.NewAppError("workspace.form_linked_not_found", http.StatusNotFound)
	}

	// A single-select's options belong to the form's table, which the user
	// already reads; a link's rows are another table's.
	if !form.Fields[i].SingleSelect && !a.canReadTable(ctx, *user, form.WorkspaceID, tableID) {
		return nil, model.NewAppError("workspace.form_linked_not_found", http.StatusNotFound)
	}

	tableName, err := a.Store.Workspace.GetTableName(tableID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, model.NewAppError("workspace.form_linked_not_found", http.StatusNotFound)
	}

	if err != nil {
		tlog.Errorw("Failed to retrieve the linked table of a form",
			"form_id", form.ID,
			"table_id", tableID,
			"error", err,
		)
		return nil, model.NewAppError("workspace.form_linked_failed", http.StatusInternalServerError)
	}

	// One row past the page tells whether another page follows.
	var picks []pickField
	if !form.Fields[i].SingleSelect {
		picks = []pickField{{form.TableID, form.Fields[i].HeaderName}}
	}

	access := a.pickScope(*user, form.WorkspaceID, tableID, picks)
	rows, err := a.Store.Workspace.GetLinkedRecordsByName(ctx, tableName, search, nil, limit+1, (page-1)*limit, access)
	if err != nil {
		tlog.Errorw("Failed to retrieve linked items for a form",
			"form_id", form.ID,
			"table_id", tableID,
			"error", err,
		)
		return nil, model.NewAppError("workspace.form_linked_failed", http.StatusInternalServerError)
	}

	response := model.LinkedItemsResponse{Items: []model.FormLinkedItem{}, HasMore: len(rows) > limit}
	for _, row := range rows[:min(len(rows), limit)] {
		id, _ := row["id"].(string)
		name, _ := row["name"].(string)
		color, _ := row["color"].(string)
		response.Items = append(response.Items, model.FormLinkedItem{ID: id, Name: name, Color: color})
	}

	return &response, nil
}

// A filled honeypot is dropped without an error and answered with a made-up id,
// so a bot cannot tell it was caught.
func (a *App) SubmitForm(ctx context.Context, token string, request model.FormSubmitRequest, user *model.User) (string, *model.AppError) {
	ctx, cancel := a.dbCtx(ctx)
	defer cancel()

	form, appErr := a.getFormByToken(ctx, token, user)
	if appErr != nil {
		return "", appErr
	}

	if !a.canSubmitForm(*user, form) {
		return "", model.NewAppError("workspace.forbidden", http.StatusForbidden)
	}

	if request.Honeypot != "" {
		return model.NewID(), nil
	}

	allowed, err := a.formSubmitLimiter().Allow(user.ID, token)
	if err != nil {
		tlog.Errorw("Failed to check form submit rate limit", "error", err)
		return "", model.NewAppError("workspace.form_submit_failed", http.StatusInternalServerError)
	}

	if !allowed {
		return "", model.NewAppError("link.rate_limited", http.StatusTooManyRequests)
	}

	restricted := a.restrictedFieldsFor(*user, form.WorkspaceID, form.TableID)
	kept := a.withKeptFields(ctx, form.TableID, nil)
	for _, v := range request.Fields {
		_, limited := restricted[v.Name]
		if (limited || kept[v.Name] != "") && formAnswered(v.Value) {
			return "", model.NewAppError("workspace.field_not_editable", http.StatusForbidden)
		}
	}

	fields := make(map[string]model.WorkspaceFormField, len(form.Fields))
	fileFields := map[string]model.WorkspaceFormField{}
	// A field the role limits, or a link to a table the submitter does not
	// see in Grid, is filled as a read-only one is: with the form's default,
	// which the submitter does not choose.
	for _, f := range form.Fields {
		_, limited := restricted[f.HeaderName]
		switch {
		case !f.Visible || isCalculationField(f) || model.IsServerKeptColumn(f.HeaderName) || kept[f.HeaderName] != "":
		case isFileField(f):
			if !limited {
				fileFields[f.HeaderName] = f
			}
		default:
			f.ReadOnly = f.ReadOnly || limited || a.unseenFormLink(ctx, *user, form.WorkspaceID, f)
			fields[f.HeaderName] = f
		}
	}

	now := time.Now().Unix()
	task := model.FormTask{
		ID:        model.NewID(),
		CreatedBy: user.ID,
		CreatedAt: now,
		Values:    map[string]any{},
		Links:     map[string][]string{},
		Selects:   map[string]string{},
	}

	submitted := make(map[string]any, len(request.Fields))
	for _, v := range request.Fields {
		if f, ok := fields[v.Name]; ok && !f.ReadOnly {
			submitted[v.Name] = v.Value
		}
	}

	for name, f := range fields {
		if f.ReadOnly {
			submitted[name] = f.DefaultValue
		}
	}

	// The page never receives a field the role hides, so a rule watching one
	// sees it empty there and must here, though its default is still stored.
	seenByRules := maps.Clone(fields)
	for name := range fields {
		if restricted[name] == model.FieldAccessHidden {
			delete(seenByRules, name)
		}
	}

	var hidden []string
	for name, f := range fields {
		withSelf := maps.Clone(seenByRules)
		withSelf[name] = f
		if !formFieldShown(name, withSelf, submitted) {
			hidden = append(hidden, name)
		}
	}

	for name, f := range fileFields {
		withFile := maps.Clone(seenByRules)
		withFile[name] = f
		if !formFieldShown(name, withFile, submitted) {
			delete(fileFields, name)
		}
	}

	for _, name := range hidden {
		delete(fields, name)
	}

	fileIDs := map[string][]string{}
	linkTables := map[string]bool{}
	// The editor's defaults were checked against the tables the editor sees,
	// so the submitter's narrower view must not refuse them.
	defaultLinkTables := map[string]bool{}
	if slices.ContainsFunc(form.Fields, func(f model.WorkspaceFormField) bool {
		return isMasterLinkField(f) && (f.Visible || f.DefaultValue != "")
	}) {
		tables, appErr := a.formLinkableTables(ctx, form)
		if appErr != nil {
			return "", appErr
		}

		for _, t := range tables {
			defaultLinkTables[t.ID] = true
		}

		for _, t := range a.visibleLinkTables(*user, form, tables) {
			linkTables[t.ID] = true
		}
	}

	sentFiles := map[string]bool{}
	for _, v := range request.Fields {
		if _, ok := fileFields[v.Name]; !ok {
			continue
		}

		ids, ok := formFileIDs(v.Value)
		if !ok {
			return "", model.NewAppError("request.invalid", http.StatusBadRequest)
		}

		for _, id := range ids {
			if sentFiles[id] {
				return "", model.NewAppError("request.invalid", http.StatusBadRequest)
			}

			sentFiles[id] = true
		}

		fileIDs[v.Name] = ids
	}

	for name, value := range submitted {
		field, ok := fields[name]
		if !ok {
			continue
		}

		if field.ReadOnly {
			if appErr := a.setFormDefault(ctx, form.WorkspaceID, field, defaultLinkTables, &task); appErr != nil {
				return "", appErr
			}

			continue
		}

		if appErr := a.setFormValue(ctx, form.WorkspaceID, field, value, linkTables, &task); appErr != nil {
			return "", appErr
		}
	}

	if appErr := a.requireFormRecordsAllowed(*user, form.WorkspaceID, fields, task); appErr != nil {
		return "", appErr
	}

	for name, ids := range task.Links {
		field, ok := fields[name]
		if !ok || field.ReadOnly || field.SingleSelect {
			continue
		}

		if appErr := a.requirePickable(ctx, *user, form.WorkspaceID, form.TableID, name, field.ParentTableID, ids); appErr != nil {
			return "", appErr
		}
	}

	if appErr := a.presetFormValues(ctx, form, defaultLinkTables, &task); appErr != nil {
		return "", appErr
	}

	for name, ids := range task.Links {
		if len(ids) < 2 {
			continue
		}

		header, err := a.linkFieldHeader(form.TableID, name)
		if err != nil {
			tlog.Errorw("Failed to read a form's link field", "form_id", form.ID, "field", name, "error", err)
			return "", model.NewAppError("workspace.form_submit_failed", http.StatusInternalServerError)
		}

		if header != nil && header.SingleLink {
			return "", model.NewAppError("workspace.task_link_single", http.StatusBadRequest)
		}
	}

	locksRow := false
	if status := task.Selects["status"]; status != "" && status != "0" {
		allowed, locks := a.statusMoveAllowed(*user, form.WorkspaceID, form.TableID, "", status)
		if !allowed {
			return "", model.NewAppError("workspace.status_move_not_allowed", http.StatusForbidden)
		}

		locksRow = locks
	}

	for _, f := range fields {
		if !f.Required || f.ReadOnly {
			continue
		}

		if isCheckboxField(f) {
			if task.Values[f.HeaderName] != 1 {
				return "", model.NewAppError("workspace.form_submit_required_field", http.StatusBadRequest)
			}

			continue
		}

		value, ok := task.Values[f.HeaderName]
		if (!ok || value == nil || value == "") && len(task.Links[f.HeaderName]) == 0 {
			return "", model.NewAppError("workspace.form_submit_required_field", http.StatusBadRequest)
		}
	}

	for name, f := range fileFields {
		if f.Required && len(fileIDs[name]) == 0 {
			return "", model.NewAppError("workspace.form_submit_required_field", http.StatusBadRequest)
		}
	}

	start, _ := task.Values["start_date"].(string)
	due, _ := task.Values["due_date"].(string)
	if start != "" && due != "" && start > due {
		return "", model.NewAppError("workspace.task_dates_reversed", http.StatusBadRequest)
	}

	submission := model.WorkspaceFormSubmission{
		ID:          model.NewID(),
		FormID:      form.ID,
		TaskID:      task.ID,
		SubmittedBy: user.ID,
		SubmittedAt: now,
	}

	if len(fileIDs) > 0 {
		if appErr := a.attachFormFiles(ctx, form, fileFields, fileIDs, &task); appErr != nil {
			return "", appErr
		}
	}

	if locksRow {
		task.LocksRow = true
		task.LockedFields = a.rowLockFields(form.TableID)
	}

	row, err := a.Store.Workspace.CreateFormTask(ctx, form.WorkspaceID, form.TableID, task, submission)
	if err != nil || row == nil {
		a.demoteFormFiles(ctx, form, task.Attachments)
	}

	switch {
	case errors.Is(err, model.ErrLinkTargetMissing), errors.Is(err, model.ErrValueRejected):
		return "", model.NewAppError("request.invalid", http.StatusBadRequest)
	case errors.Is(err, model.ErrSingleLink):
		return "", model.NewAppError("workspace.task_link_single", http.StatusBadRequest)
	case errors.Is(err, model.ErrDocumentClosed):
		return "", model.NewAppError("workspace.document_closed", http.StatusConflict)
	case errors.Is(err, sql.ErrNoRows):
		return "", model.NewAppError("workspace.view_or_field_not_found", http.StatusNotFound)
	case err != nil:
		tlog.Errorw("Failed to create a row from a form",
			"workspace_id", form.WorkspaceID,
			"table_id", form.TableID,
			"form_id", form.ID,
			"error", err,
		)
		return "", model.NewAppError("workspace.form_submit_failed", http.StatusInternalServerError)
	case row == nil:
		return "", model.NewAppError("workspace.form_not_found", http.StatusNotFound)
	}

	a.dropPendingFormFiles(ctx, form, task.Attachments)
	a.publishTaskRow(ctx, "task_created", form.WorkspaceID, form.TableID, task.ID)
	a.publishDocuments(ctx, form.WorkspaceID, form.TableID, []string{task.ID})

	name, _ := task.Values["name"].(string)
	assignee, _ := task.Values["assignee"].(string)
	// The row is saved, so a failed announcement must not report the submission
	// as failed and invite a second one.
	_ = a.announceTaskCreated(form.WorkspaceID, form.TableID, task.ID, name, assignee, *user)

	return task.ID, nil
}

// formFieldsFor leaves out the fields the user's role hides and makes the
// ones it lets them only read read-only, as an app's page does. A
// calculation is never answered, so it stays as it is.
func formFieldsFor(fields []model.WorkspaceFormField, restricted map[string]string) []model.WorkspaceFormField {
	if len(restricted) == 0 {
		return fields
	}

	kept := make([]model.WorkspaceFormField, 0, len(fields))
	for _, f := range fields {
		access, limited := restricted[f.HeaderName]
		if limited && access == model.FieldAccessHidden {
			continue
		}

		f.ReadOnly = f.ReadOnly || limited && !isCalculationField(f)
		kept = append(kept, f)
	}

	return kept
}

// formAnswered is whether a sent value writes anything: a blank, false or
// an empty list does not.
func formAnswered(value any) bool {
	switch v := value.(type) {
	case nil:
		return false
	case string:
		return strings.TrimSpace(v) != ""
	case bool:
		return v
	case []any:
		return len(v) > 0
	}

	return true
}

// requireFormRecordsAllowed refuses the links the submitter chose to records
// their roles do not let them see, as Grid does. Defaults the form's editor
// set are not the submitter's choice and are left alone.
func (a *App) requireFormRecordsAllowed(user model.User, workspaceID string, fields map[string]model.WorkspaceFormField, task model.FormTask) *model.AppError {
	in := a.buildAccessInput(user, workspaceID)
	if in.Unread {
		return model.NewAppError("workspace.form_submit_failed", http.StatusInternalServerError)
	}

	limits := a.resolveAccess(in).RecordLimits()
	for name, ids := range task.Links {
		field, ok := fields[name]
		allowed := limits[field.ParentTableID]
		if !ok || field.ReadOnly || len(allowed) == 0 {
			continue
		}

		for _, id := range ids {
			if !slices.Contains(allowed, id) {
				return model.NewAppError("workspace.record_not_allowed", http.StatusForbidden)
			}
		}
	}

	return nil
}

// Moved before the row is written, as the files cannot be part of its
// transaction; SubmitForm moves them back when the row is not written.
func (a *App) attachFormFiles(ctx context.Context, form *model.WorkspaceFormWithFields, fileFields map[string]model.WorkspaceFormField, fileIDs map[string][]string, task *model.FormTask) *model.AppError {
	storageID, err := a.primaryStorageID()
	if err != nil {
		tlog.Errorw("Failed to get primary storage", "form_id", form.ID, "error", err)
		return model.NewAppError("workspace.form_submit_failed", http.StatusInternalServerError)
	}

	for _, name := range slices.Sorted(maps.Keys(fileIDs)) {
		attachments, err := a.pendingFormAttachments(ctx, storageID, form, *task, fileFields[name], fileIDs[name])
		if errors.Is(err, errPendingFileMissing) {
			return model.NewAppError("workspace.form_file_missing", http.StatusBadRequest)
		}

		if err != nil {
			tlog.Errorw("Failed to read a form's uploaded files",
				"form_id", form.ID,
				"storage_id", storageID,
				"error", err,
			)
			return model.NewAppError("workspace.form_submit_failed", http.StatusInternalServerError)
		}

		task.Attachments = append(task.Attachments, attachments...)
	}

	if err := a.promoteFormFiles(ctx, form, task.Attachments); err != nil {
		tlog.Errorw("Failed to move a form's uploaded files to its row",
			"form_id", form.ID,
			"task_id", task.ID,
			"error", err,
		)
		return model.NewAppError("workspace.form_submit_failed", http.StatusInternalServerError)
	}

	return nil
}

// requireFormSubmissionsAccess opens a form's submissions to who builds the
// form, and to who may open both form views and the table's grid, since the
// submissions are the grid's rows.
func (a *App) requireFormSubmissionsAccess(ctx context.Context, user model.User, workspaceID, tableID string) *model.AppError {
	builds := a.canChangeTableViews(user, workspaceID, tableID, model.PermissionUpdateWorkspaceView)
	views := a.ProjectWorkspaceHasPermission(user, workspaceID, model.PermissionViewForm) &&
		a.ProjectWorkspaceHasPermission(user, workspaceID, model.PermissionViewGrid)

	if !builds && !views {
		return model.NewAppError("workspace.forbidden", http.StatusForbidden)
	}

	if !a.canReadTable(ctx, user, workspaceID, tableID) {
		return model.NewAppError("workspace.forbidden", http.StatusForbidden)
	}

	return nil
}

func (a *App) GetFormSubmissions(ctx context.Context, workspaceID, tableID, formID string, filter model.FormSubmissionsFilter, page int, user model.User) (*model.FormSubmissionsPage, *model.AppError) {
	if page < 1 {
		page = 1
	}

	ctx, cancel := a.dbCtx(ctx)
	defer cancel()

	form, appErr := a.submissionsForm(ctx, workspaceID, tableID, formID, user)
	if appErr != nil {
		return nil, appErr
	}

	failed := model.NewAppError("workspace.form_submissions_failed", http.StatusInternalServerError)

	tableName, err := a.Store.Workspace.GetTableName(tableID)
	if err != nil {
		tlog.Errorw("Failed to retrieve the table of form submissions",
			"form_id", formID,
			"table_id", tableID,
			"error", err,
		)
		return nil, failed
	}

	// The grid leaves out rows an assigned-only user may not see, so their
	// submissions are left out too rather than shown without their answers.
	filter.TableName = tableName
	filter.Access = a.rowScope(user, workspaceID, tableID)

	submissions, err := a.Store.Workspace.GetFormSubmissions(ctx, formID, filter, submissionsPageSize, (page-1)*submissionsPageSize)
	if err != nil {
		tlog.Errorw("Failed to retrieve form submissions",
			"form_id", formID,
			"error", err,
		)
		return nil, failed
	}

	total, err := a.Store.Workspace.CountFormSubmissions(ctx, formID, filter)
	if err != nil {
		tlog.Errorw("Failed to count form submissions",
			"form_id", formID,
			"error", err,
		)
		return nil, failed
	}

	hidden := a.hiddenFieldsFor(user, workspaceID, tableID)
	fields := slices.DeleteFunc(slices.Clone(form.Fields), func(f model.WorkspaceFormField) bool { return hidden[f.HeaderName] })
	result := &model.FormSubmissionsPage{Items: submissions, Total: total, Fields: fields, PublicToken: form.PublicToken}

	if err := a.nameSubmitters(result.Items); err != nil {
		tlog.Errorw("Failed to retrieve form submitters",
			"form_id", formID,
			"error", err,
		)
		return nil, failed
	}

	if err := a.attachSubmissionRows(ctx, result.Items, workspaceID, tableID, user); err != nil {
		tlog.Errorw("Failed to retrieve the rows of form submissions",
			"form_id", formID,
			"error", err,
		)
		return nil, failed
	}

	for _, item := range result.Items {
		stripHiddenValues([]map[string]any{item.Row}, hidden)
	}

	return result, nil
}

func (a *App) submissionsForm(ctx context.Context, workspaceID, tableID, formID string, user model.User) (*model.WorkspaceFormWithFields, *model.AppError) {
	if !a.Server.License.HasForms() {
		return nil, model.NewAppError("license.feature_unavailable", http.StatusPaymentRequired)
	}

	if appErr := a.requireFormSubmissionsAccess(ctx, user, workspaceID, tableID); appErr != nil {
		return nil, appErr
	}

	return a.getTableForm(ctx, workspaceID, tableID, formID, user)
}

func (a *App) nameSubmitters(submissions []model.WorkspaceFormSubmission) error {
	var submitterIDs []string
	for _, s := range submissions {
		if s.SubmittedBy != "" && !slices.Contains(submitterIDs, s.SubmittedBy) {
			submitterIDs = append(submitterIDs, s.SubmittedBy)
		}
	}

	users, err := a.Store.User.GetByIDs(submitterIDs)
	if err != nil {
		return err
	}

	submitters := make(map[string]model.FormMember, len(users))
	for _, u := range users {
		submitters[u.ID] = formMember(u)
	}

	for i, s := range submissions {
		if info, ok := submitters[s.SubmittedBy]; ok {
			submissions[i].SubmitterInfo = &info
		}
	}

	return nil
}

func (a *App) attachSubmissionRows(ctx context.Context, submissions []model.WorkspaceFormSubmission, workspaceID, tableID string, user model.User) error {
	if len(submissions) == 0 {
		return nil
	}

	tableName, err := a.Store.Workspace.GetTableName(tableID)
	if err != nil {
		return err
	}

	colTypes, err := a.Store.Workspace.GetTableColumnTypes(tableName)
	if err != nil {
		return err
	}

	taskIDs := make([]string, 0, len(submissions))
	for _, s := range submissions {
		taskIDs = append(taskIDs, s.TaskID)
	}

	rows, err := a.Store.Workspace.GetTasksByIDs(ctx, tableName, taskIDs, a.rowScope(user, workspaceID, tableID))
	if err != nil {
		return err
	}

	headers := a.buildTableHeaders(tableID, colTypes, false, true)
	a.withCalculatedValues(a.withRollupViewer(ctx, user, workspaceID), tableID, headers, rows)
	a.hydrateLinkedAndSingleSelect(ctx, rows, headers)
	a.restrictLinkedItems(ctx, rows, headers, user, workspaceID)
	a.hydrateFileAttachments(ctx, rows, headers, tableID)

	byID := make(map[string]map[string]any, len(rows))
	for _, row := range rows {
		if id, _ := row["id"].(string); id != "" {
			byID[id] = row
		}
	}

	for i, s := range submissions {
		submissions[i].Row = byID[s.TaskID]
	}

	return nil
}

// Open to whoever would see its view in the grid: a member of its workspace who
// is shown the view and may read its table.
func (a *App) getFormByToken(ctx context.Context, token string, user *model.User) (*model.WorkspaceFormWithFields, *model.AppError) {
	if user == nil {
		return nil, model.NewAppError("workspace.form_login_required", http.StatusUnauthorized)
	}

	if !a.Server.License.HasForms() {
		return nil, model.NewAppError("license.feature_unavailable", http.StatusPaymentRequired)
	}

	form, err := a.Store.Workspace.GetFormByToken(ctx, token)
	if err != nil {
		tlog.Errorw("Failed to retrieve form by its link", "error", err)
		return nil, model.NewAppError("workspace.form_get_failed", http.StatusInternalServerError)
	}

	if form == nil {
		return nil, model.NewAppError("workspace.form_not_found", http.StatusNotFound)
	}

	if appErr := a.requireFormOpen(ctx, *user, form); appErr != nil {
		return nil, appErr
	}

	return form, nil
}

func (a *App) unseenFormLink(ctx context.Context, user model.User, workspaceID string, f model.WorkspaceFormField) bool {
	return f.LinkedID != "" && !f.SingleSelect && f.ParentTableID != "" && !a.canReadTable(ctx, user, workspaceID, f.ParentTableID)
}

func (a *App) canSubmitForm(user model.User, form *model.WorkspaceFormWithFields) bool {
	return a.CanPerformRowAction(user, form.WorkspaceID, form.TableID, model.PermissionCreateTask, model.PermissionCreateTask)
}

// An empty value leaves the column to its default.
func (a *App) setFormValue(ctx context.Context, workspaceID string, field model.WorkspaceFormField, value any, linkTables map[string]bool, task *model.FormTask) *model.AppError {
	invalid := model.NewAppError("request.invalid", http.StatusBadRequest)

	switch value.(type) {
	case nil, string, float64, bool:
	default:
		return invalid
	}

	text, isText := value.(string)
	name := field.HeaderName

	switch {
	case field.LinkedID != "" && field.SingleSelect:
		if text == "" || text == "0" {
			return nil
		}

		options, err := a.Store.Workspace.GetSingleSelectOptions(ctx, field.LinkedID, []string{text})
		if err != nil {
			tlog.Errorw("Failed to check a form's single-select option",
				"field", name,
				"error", err,
			)
			return model.NewAppError("workspace.form_submit_failed", http.StatusInternalServerError)
		}

		if options[text] == nil {
			return invalid
		}

		task.Values[name] = text
		task.Selects[name] = text

	case field.LinkedID != "":
		var ids []string
		for _, id := range strings.Split(text, ",") {
			id = strings.TrimSpace(id)
			if id == "" {
				continue
			}

			if !validLinkID(id) {
				return invalid
			}

			ids = append(ids, id)
		}

		if len(ids) > maxLinkChanges {
			return invalid
		}

		if len(ids) > 0 {
			task.Links[name] = ids
		}

	case field.FieldType == "link":
		return nil

	case field.FieldType == "default_date" || field.FieldType == "date":
		if value != nil && !isText {
			return invalid
		}

		day, ok := taskDay(text)
		if !ok {
			return invalid
		}

		if day != "" {
			task.Values[name] = day
		}

	case isAssigneeField(field):
		if text == "" {
			return nil
		}

		members, err := a.Store.Workspace.GetMemberUserIDs(ctx, workspaceID, []string{text})
		if err != nil {
			tlog.Errorw("Failed to check the assignee's membership",
				"workspace_id", workspaceID,
				"user_id", text,
				"error", err,
			)
			return model.NewAppError("workspace.form_submit_failed", http.StatusInternalServerError)
		}

		if len(members) == 0 {
			return invalid
		}

		task.Values[name] = text

	case isCheckboxField(field):
		checked := false
		switch v := value.(type) {
		case string:
			checked = v != "" && v != "false" && v != "0"
		case bool:
			checked = v
		case float64:
			checked = v != 0
		}

		task.Values[name] = 0
		if checked {
			task.Values[name] = 1
		}

	case value == nil || isText && strings.TrimSpace(text) == "":
		return nil

	case field.FieldType == "number" || field.FieldType == "decimal":
		number, ok := formNumber(value)
		if !ok {
			// A decimal written with a comma, such as 1,5, still has a decimal part.
			if text, isText := value.(string); isText && field.FieldType == "number" {
				if _, decimal := formNumber(strings.Replace(text, ",", ".", 1)); decimal {
					return model.NewAppError("workspace.form_submit_whole_number", http.StatusBadRequest)
				}
			}

			return model.NewAppError("workspace.form_submit_number_invalid", http.StatusBadRequest)
		}

		// A number column holds whole numbers and would round a decimal.
		if field.FieldType == "number" && number != math.Trunc(number) {
			return model.NewAppError("workspace.form_submit_whole_number", http.StatusBadRequest)
		}

		if !fitsNumberColumn(field.FieldType, number) {
			return model.NewAppError("workspace.form_submit_number_too_large", http.StatusBadRequest)
		}

		task.Values[name] = number

	case isMasterLinkField(field):
		if !linkTables[text] {
			return invalid
		}

		task.Values[name] = text

	case field.FieldType == "url" && (!isText || !safeLink(text)):
		return invalid

	case isText && !fitsTextColumn(name, text):
		return model.NewAppError("workspace.form_submit_text_too_long", http.StatusBadRequest)

	default:
		task.Values[name] = value
	}

	return nil
}

func formMember(u model.User) model.FormMember {
	return model.FormMember{ID: u.ID, Name: u.Name, Lastname: u.LastName, Photo: u.Photo}
}

func formShows(form *model.WorkspaceFormWithFields, match func(model.WorkspaceFormField) bool) bool {
	return slices.ContainsFunc(form.Fields, func(f model.WorkspaceFormField) bool {
		return f.Visible && match(f)
	})
}

// formFileIDs reads a file field's value: the ids of its uploads, comma
// separated.
func formFileIDs(value any) ([]string, bool) {
	if value == nil {
		return nil, true
	}

	text, ok := value.(string)
	if !ok {
		return nil, false
	}

	var ids []string
	for _, id := range strings.Split(text, ",") {
		id = strings.TrimSpace(id)
		if id == "" {
			continue
		}

		if !validLinkID(id) || slices.Contains(ids, id) {
			return nil, false
		}

		ids = append(ids, id)
	}

	return ids, len(ids) <= maxFormFiles
}

func isCalculationField(f model.WorkspaceFormField) bool {
	return f.FieldType == "calculations"
}

// calculatedFields names the fields the form's shown calculations read.
func calculatedFields(fields []model.WorkspaceFormField) map[string]bool {
	read := map[string]bool{}
	for _, f := range fields {
		if !f.Visible || !isCalculationField(f) || f.Formula == nil {
			continue
		}

		for _, arg := range f.Formula.Args {
			if arg.Type == "field" {
				read[stripFormulaQuotes(arg.Value)] = true
			}
		}
	}

	return read
}

// stripFormulaQuotes reads a formula argument as the grid does, without the
// quotes around it.
func stripFormulaQuotes(s string) string {
	if len(s) >= 2 && (s[0] == '"' && s[len(s)-1] == '"' || s[0] == '\'' && s[len(s)-1] == '\'') {
		return s[1 : len(s)-1]
	}

	return s
}

func isAssigneeField(f model.WorkspaceFormField) bool {
	return f.FieldType == "assignee" || f.FieldType == "default_assignee"
}

func isMasterLinkField(f model.WorkspaceFormField) bool {
	return f.FieldType == "master link"
}

func isCheckboxField(f model.WorkspaceFormField) bool {
	return f.FieldType == "bool" || f.FieldType == "checkbox"
}

func formNumber(value any) (float64, bool) {
	var number float64
	switch v := value.(type) {
	case float64:
		number = v
	case string:
		parsed, err := strconv.ParseFloat(strings.TrimSpace(v), 64)
		if err != nil {
			return 0, false
		}

		number = parsed
	default:
		return 0, false
	}

	return number, !math.IsNaN(number) && !math.IsInf(number, 0)
}

// fitsNumberColumn reports whether number fits its column: a number field is
// a DECIMAL(10,0) and a decimal field a DECIMAL(20,2).
func fitsNumberColumn(fieldType string, number float64) bool {
	if fieldType == "number" {
		return math.Abs(number) < 1e10
	}

	return math.Abs(number) < 1e18
}

// fitsTextColumn reports whether text fits its column: a task's name is a
// VARCHAR(255) and every other text column a TEXT.
func fitsTextColumn(column, text string) bool {
	if column == "name" {
		return fitsVarchar(text)
	}

	return len(text) <= maxTaskDescription
}

// A single-select's options table has the field's own table as its parent, so
// the parent is the target only for a link.
func pickedTable(f model.WorkspaceFormField) string {
	if f.SingleSelect || f.ParentTableID == "" {
		return f.LinkedID
	}

	return f.ParentTableID
}
