// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package model

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"unicode/utf8"
)

// ErrLinkTargetMissing is returned when a task is to be linked to a row that
// is not in the linked table.
var ErrLinkTargetMissing = errors.New("a linked row does not exist")

var ErrValueRejected = errors.New("a value does not fit its column")

// ErrSingleLink is returned when a write would give a single link field more
// than one record.
var ErrSingleLink = errors.New("a single link holds more than one record")

// ErrSingleBackLink is ErrSingleLink met on the other side of a link both
// ways: a record picked already holds the one record its own link takes.
var ErrSingleBackLink = fmt.Errorf("a picked record's single link is taken: %w", ErrSingleLink)

// NewTaskFields holds what a task may be created with besides its name. A
// zero value leaves that field empty.
type NewTaskFields struct {
	Status      string  `json:"status"`
	Assignee    string  `json:"assignee"`
	StartDate   TaskDay `json:"start_date"`
	DueDate     TaskDay `json:"due_date"`
	Description string  `json:"description"`
}

// TaskDay is a start or due date as a client sent it.
//
// TODO: take only text a release after dates became days. Until then a tab
// opened before still sends a Unix time as a number.
type TaskDay string

func (d *TaskDay) UnmarshalJSON(b []byte) error {
	var text string
	if err := json.Unmarshal(b, &text); err == nil {
		*d = TaskDay(text)
		return nil
	}

	var number json.Number
	if err := json.Unmarshal(b, &number); err != nil {
		return err
	}

	*d = TaskDay(number.String())
	return nil
}

// ErrFormChanged is returned when a form to be saved was changed since the
// caller read it.
var ErrFormChanged = errors.New("the form was changed since it was read")

// ErrFolderCycle is returned when a folder is to be moved into itself or into
// a folder inside it.
var ErrFolderCycle = errors.New("a folder cannot be moved inside itself")

// ErrFolderHasTables is returned when a folder to be deleted, or a folder
// inside it, still holds a table.
var ErrFolderHasTables = errors.New("the folder still holds tables")

// LinkingTable is a table with a link column to a table about to be deleted.
type LinkingTable struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

var serverKeptColumns = map[string]bool{
	"id":             true,
	"created_at":     true,
	"created_by":     true,
	"updated_at":     true,
	"deleted_at":     true,
	"parent_task_id": true,
}

// IsServerKeptColumn reports whether a task table column is set only by the
// server, never from a request. MySQL matches column names in any case, so
// the check does too.
func IsServerKeptColumn(name string) bool {
	return serverKeptColumns[strings.ToLower(name)]
}

type Workspace struct {
	ID              string            `json:"id"`
	Title           string            `json:"title"`
	Description     string            `json:"description"`
	StartDate       int64             `json:"start_date"`
	EndDate         int64             `json:"end_date"`
	Prefix          string            `json:"pre_fix"`
	Tables          []WorkspaceTable  `json:"tables"`
	Members         []WorkspaceMember `json:"members"`
	CreatedAt       int64             `json:"created_at"`
	UpdatedAt       int64             `json:"updated_at"`
	DeletedAt       int64             `json:"deleted_at"`
	Folders         []WorkspaceFolder `json:"folders"`
	UserPermissions []string          `json:"user_permissions"`
	UserRoles       []string          `json:"user_roles,omitempty"`
	CanDelete       bool              `json:"can_delete,omitempty"`
	GroupCount      int               `json:"group_count,omitempty"`
	TableCount      int               `json:"table_count,omitempty"`
	MemberCount     int               `json:"member_count,omitempty"`
}

type ProjectWorkspacePatch struct {
	Name        string `json:"name"`
	Description string `json:"description"`
}

type ProjectWorkspaceDetails struct {
	Workspace Workspace              `json:"workspace"`
	Members   []WorkspaceMember      `json:"members"`
	Groups    []WorkspaceGroup       `json:"groups"`
	Roles     []ProjectWorkspaceRole `json:"roles"`
}

type LinkedItem struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// Restricted marks a linked task the user may not see, sent without its
	// name.
	Restricted bool `json:"restricted,omitempty"`
}

type WorkspaceLinkedItems struct {
	TableID       string       `json:"table_id"`
	TableName     string       `json:"table_name"`
	LinkedItems   []string     `json:"linked_items"`
	ItemFieldName string       `json:"item_field_name"`
	ItemNames     []LinkedItem `json:"item_names"`
}

type WorkspaceMember struct {
	ID               string            `json:"id"`
	UserID           string            `json:"user_id"`
	WorkspaceID      string            `json:"workspace_id"`
	Role             string            `json:"role"`
	DateJoined       int64             `json:"date_joined"`
	Permissions      []string          `json:"permissions,omitempty"`
	PerTableMode     bool              `json:"per_table_mode,omitempty"`
	TablePermissions []TablePermission `json:"table_permissions,omitempty"`
	UserInfo         User              `json:"user_info"`
}

var TableIcons = map[string]bool{
	"DocumentIcon": true, "TableCellsIcon": true, "ChartBarIcon": true, "CalendarIcon": true,
	"ListBulletIcon": true, "ClipboardDocumentListIcon": true, "CircleStackIcon": true,
	"ServerIcon": true, "BookOpenIcon": true, "SparklesIcon": true, "Squares2X2Icon": true,
	"RectangleStackIcon": true, "QueueListIcon": true, "PresentationChartBarIcon": true,
	"NumberedListIcon": true, "FlagIcon": true, "StarIcon": true, "BoltIcon": true,
	"UserCircleIcon": true, "MapPinIcon": true, "GlobeAltIcon": true, "PhotoIcon": true,
	"TagIcon": true, "FireIcon": true, "HomeIcon": true,
}

type WorkspaceTable struct {
	ID                string                   `json:"id"`
	WorkspaceID       string                   `json:"workspace_id"`
	Name              string                   `json:"name"`
	DisplayName       sql.NullString           `json:"display_name"`
	Icon              string                   `json:"icon,omitempty"`
	ParentTableID     string                   `json:"parent_table_id"`
	Linked            bool                     `json:"linked"`
	SingleSelect      bool                     `json:"single_select"`
	DataBase          []map[string]interface{} `json:"data_base"`
	Headers           []WorkspaceHeaders       `json:"headers"`
	Views             []WorkspaceView          `json:"views"`
	Options           []WorkspaceView          `json:"options"`
	BothDirectionLink bool                     `json:"both_direction_link,omitempty"`
	SecondTableID     string                   `json:"second_table_id,omitempty"`
	FolderID          string                   `json:"folder_id,omitempty"`
	SubtaskProject    *WorkspaceTable          `json:"subtask_project,omitempty"`
	WorkspaceName     string                   `json:"workspace_name,omitempty"`
	Prefix            string                   `json:"prefix,omitempty"`
	Filters           []SavedFilterWithPayload `json:"filters,omitempty"`
	Total             int                      `json:"total,omitempty"`
	RootTotal         int                      `json:"root_total,omitempty"`
}

// AllWorkspaceTasksPage is one page of the task report. Total and RootTotal
// are left out when the caller asked not to count, as it does when only the
// page changes.
type AllWorkspaceTasksPage struct {
	DataBase  []map[string]interface{} `json:"data_base"`
	Total     *int                     `json:"total,omitempty"`
	RootTotal *int                     `json:"root_total,omitempty"`
	Headers   []WorkspaceHeaders       `json:"headers"`
	Filters   []SavedFilterWithPayload `json:"filters"`
}

// TaskSource is one task table to read from, with the conditions its rows
// must meet.
type TaskSource struct {
	TableID   string
	TableName string
	Filter    SQLFilter
	// Columns, when set, are the table's columns, so a sort by a column the
	// table lacks treats its rows as empty there.
	Columns map[string]bool
}

// TaskKey identifies a task among several tables.
type TaskKey struct {
	TableID string
	ID      string
}

// AssignedSection is one due-date group of the user's assigned tasks: how
// many there are and one page of them. Next is where the following page
// starts, and is empty on the last page.
type AssignedSection struct {
	Key   string                   `json:"key"`
	Total int                      `json:"total"`
	Tasks []map[string]interface{} `json:"tasks"`
	Next  string                   `json:"next,omitempty"`
}

// AssignedTable is what the assigned tasks page shows about a task's table.
type AssignedTable struct {
	WorkspaceID   string `json:"workspace_id"`
	WorkspaceName string `json:"workspace_name"`
	TableName     string `json:"table_name"`
	ViewID        string `json:"view_id"`
}

// KanbanColumnPage is one column of a Kanban board: how many cards it holds
// and one page of them. Next is where the following page starts, and is
// empty on the last page.
type KanbanColumnPage struct {
	ID    string                   `json:"id"`
	Total int                      `json:"total"`
	Tasks []map[string]interface{} `json:"tasks"`
	Next  string                   `json:"next,omitempty"`
}

// KanbanPage is a page of a Kanban board, with the subtasks of the cards on
// it.
type KanbanPage struct {
	Columns  []KanbanColumnPage       `json:"columns"`
	Subtasks []map[string]interface{} `json:"subtasks"`
}

// TaskCompletion says what a task leaves open below it, and whether its
// parent is still open with nothing open below it but the task.
type TaskCompletion struct {
	OpenSubtasks int                   `json:"open_subtasks"`
	Parent       *TaskCompletionParent `json:"parent"`
}

type TaskCompletionParent struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	Open         bool   `json:"open"`
	OpenSubtasks int    `json:"open_subtasks"`
}

type AssignedToMePage struct {
	Sections []AssignedSection        `json:"sections"`
	Tables   map[string]AssignedTable `json:"tables"`
}

type StatusIndex struct {
	NameToIDs map[string][]string `json:"name_to_ids"`
	FlatList  []StatusField       `json:"flat_list"`
}

type StatusField struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	StatusType string `json:"status_type,omitempty"`
}

// MaxTaskCommentRunes is the largest rune count that always fits the
// workspace_comments.content TEXT column: 65535 bytes / 4 bytes per utf8mb4
// char (worst case) = 16383.
const MaxTaskCommentRunes = 16383

type TaskComment struct {
	ID           string `json:"id"`
	ItemID       string `json:"item_id"`
	UserID       string `json:"user_id"`
	AffectedUser string `json:"affected_user"`
	Content      string `json:"content"`
	CreatedAt    int64  `json:"created_at"`
	ActivityType string `json:"activity_type"`
	// Changes is set for a change to a document's row.
	Changes *RowChanges `json:"changes,omitempty"`
	// Document names the document an amendment was made from or into.
	Document string `json:"document,omitempty"`
}

type WorkspaceFolder struct {
	ID             string            `json:"id"`
	WorkspaceID    string            `json:"workspace_id"`
	ParentFolderID string            `json:"parent_folder_id,omitempty"`
	Name           string            `json:"name"`
	Description    string            `json:"description,omitempty"`
	IsFolder       bool              `json:"is_folder"`
	CreatedAt      int64             `json:"created_at"`
	UpdatedAt      int64             `json:"updated_at,omitempty"`
	DeletedAt      int64             `json:"deleted_at,omitempty"`
	Tables         []WorkspaceTable  `json:"tables,omitempty"`
	Children       []WorkspaceFolder `json:"children"`
}

type WorkspaceHeaders struct {
	ID           string      `json:"id,omitempty"`
	Name         string      `json:"name"`
	HeaderType   string      `json:"header_type"`
	LinkedID     string      `json:"linked_id"`
	Value        interface{} `json:"value,omitempty"`
	SingleSelect bool        `json:"single_select"`
	// SingleLink limits a link field to one record; unlike SingleSelect, its
	// target keeps its own schema.
	SingleLink         bool            `json:"single_link,omitempty"`
	ParentTableID      string          `json:"parent_table_id,omitempty"`
	ParentLinkTableID  string          `json:"parent_link_table_id,omitempty"`
	HeaderUsage        string          `json:"header_usage,omitempty"`
	LinkBothDirections bool            `json:"link_both_directions,omitempty"`
	LinkedHeaderID     string          `json:"linked_header_id,omitempty"`
	NewValues          interface{}     `json:"new_value,omitempty"`
	ChildTable         bool            `json:"child_table,omitempty"`
	LinkedName         string          `json:"linked_name"`
	DisplayName        string          `json:"display_name"`
	TableData          *WorkspaceTable `json:"table_data,omitempty"`
	Formula            *FormulaSpec    `json:"formula,omitempty"`
	StatusType         string          `json:"status_type,omitempty"`
	// ReadOnly marks a field the user's role lets them see but not change.
	ReadOnly bool `json:"read_only,omitempty"`
	// FilledBy names the table rule that fills a read-only field in:
	// "numbering", "calculated" or "fetch", with FilledFrom the link field a
	// fetch takes it through.
	FilledBy   string `json:"filled_by,omitempty"`
	FilledFrom string `json:"filled_from,omitempty"`
	// LinesParent marks the link of a lines table's rows to their document,
	// which a line keeps once it has one.
	LinesParent bool `json:"lines_parent,omitempty"`
	// NamedByRule marks the name of a table whose rules name a row added
	// without one.
	NamedByRule bool `json:"named_by_rule,omitempty"`
	// Rollup is how a rollup field is worked out in SQL for the user asking,
	// so it can be sorted and filtered by; it never leaves the server. An
	// empty one, on a rollup or a calculation over one, is neither.
	Rollup *RollupSQL `json:"-"`
	// Typed marks a calculated field whose number the table also holds in a
	// typed column, which a number filter compares; it never leaves the
	// server.
	Typed bool `json:"-"`
	// RollupResult is what a rollup gives: "number", "date" or "text".
	RollupResult string `json:"rollup_result,omitempty"`
}

type WorkspaceView struct {
	ID            string                   `json:"id"`
	WorkspaceID   string                   `json:"workspace_id"`
	TableID       string                   `json:"table_id"`
	ViewType      string                   `json:"view_type"`
	ParentTableID string                   `json:"parent_table_id,omitempty"`
	Name          string                   `json:"name"`
	TaskOrder     string                   `json:"order"`
	SelectField   string                   `json:"select_field,omitempty"`
	CreatedBy     string                   `json:"created_by"`
	CreatedAt     int64                    `json:"created_at"`
	UpdatedAt     int64                    `json:"updated_at"`
	DeletedAt     int64                    `json:"deleted_at"`
	MainView      bool                     `json:"main_view,omitempty"`
	IsPublic      bool                     `json:"is_public"`
	Filter        *FilterPayload           `json:"filter"`
	Sort          []map[string]interface{} `json:"sort,omitempty"`
}

// WorkspaceTableViewMetadata is what a table's views need besides its rows.
// Every view carries the user's active filter and its sort.
type WorkspaceTableViewMetadata struct {
	Views        []WorkspaceView
	GridSettings []WorkspaceView
	SavedFilters []SavedFilterWithPayload
}

type WorkspaceFieldData struct {
	ID            string       `json:"id"`
	WorkspaceID   string       `json:"workspace_id"`
	TableID       string       `json:"table_id"`
	Name          string       `json:"name"`
	DisplayName   string       `json:"display_name"`
	FieldType     string       `json:"field_type"`
	ParentFieldID string       `json:"parent_field_id"`
	Formula       *FormulaSpec `json:"formula,omitempty"`
	StatusType    string       `json:"status_type,omitempty"`
	CreatedAt     int64        `json:"created_at"`
	UpdatedAt     int64        `json:"updated_at"`
	DeletedAt     int64        `json:"deleted_at"`
}

// NeedsConfirmation is set when rows hold more than one link and force was
// not passed; AffectedRows is how many would lose links.
type SingleLinkUpdateResult struct {
	NeedsConfirmation bool `json:"needs_confirmation,omitempty"`
	AffectedRows      int  `json:"affected_rows,omitempty"`
}

// LinkedTableMeta is what a table's headers need to know about a table one
// of its columns links to.
type LinkedTableMeta struct {
	ParentTableID  string
	SingleSelect   bool
	BothDirections bool
}

// TableHeaderMeta is everything a table's column headers are built from,
// loaded at once rather than column by column.
type TableHeaderMeta struct {
	Fields       map[string]WorkspaceFieldData // by field name
	Links        map[string]string             // column name to linked table id
	LinkedTables map[string]LinkedTableMeta    // by linked table id
	// LinkedFieldNames maps a table id and a parent field id, joined by "/",
	// to the name of the field in that table that links back to it.
	LinkedFieldNames map[string]string
	SingleLinkFields map[string]bool
}

// systemFields maps built-in column names to their field type and display name.
var systemFields = map[string][2]string{
	"id":          {"text", "ID"},
	"name":        {"text", "Name"},
	"description": {"text", "Description"},
	// default_date is any built-in date. Start and due dates hold a day in a
	// DATE column; created and updated hold a moment as Unix seconds. Code that
	// must tell them apart reads the column type, DATE for a day.
	"start_date": {"default_date", "Start date"},
	"due_date":   {"default_date", "Due date"},
	"updated_at": {"default_date", "Updated at"},
	"created_at": {"default_date", "Created at"},
	"assignee":   {"default_assignee", "Assignee"},
	"created_by": {"default_assignee", "Created by"},
	"status":     {"status", "Status"},
}

// Reports false for a field the table no longer has.
func (m *TableHeaderMeta) DescribeFormField(tableID string, f *WorkspaceFormField) bool {
	field := SystemFieldData(tableID, f.HeaderName)
	if field == nil {
		stored, ok := m.Fields[f.HeaderName]
		if !ok {
			return false
		}

		field = &stored
	}

	linkedID := m.Links[f.HeaderName]
	linked := m.LinkedTables[linkedID]

	f.FieldType = field.FieldType
	f.DisplayName = field.DisplayName
	f.Formula = field.Formula
	f.LinkedID = linkedID
	f.SingleSelect = linked.SingleSelect
	f.SingleLink = m.SingleLinkFields[f.HeaderName]
	f.ParentTableID = linked.ParentTableID

	return true
}

// SystemFieldNames are the built-in columns every task table has, in name
// order.
func SystemFieldNames() []string {
	return slices.Sorted(maps.Keys(systemFields))
}

func SystemFieldData(tableID, fieldName string) *WorkspaceFieldData {
	meta, ok := systemFields[fieldName]
	if !ok {
		return nil
	}

	return &WorkspaceFieldData{TableID: tableID, Name: fieldName, FieldType: meta[0], DisplayName: meta[1]}
}

type TaskOrderField struct {
	Color       string                   `json:"color,omitempty"`
	ID          string                   `json:"id,omitempty"`
	Name        string                   `json:"name"`
	DisplayName string                   `json:"display_name"`
	Width       string                   `json:"width"`
	Order       []map[string]interface{} `json:"order,omitempty"` // Order is an optional array of tasks
	Visible     bool                     `json:"visible"`
}

type TaskOrder struct {
	Fields        []TaskOrderField `json:"fields"`
	Section       string           `json:"section"`
	FieldsVisible []string         `json:"fields_visible"`
}

type Filter struct {
	Field           string   `json:"field"`
	Operator        string   `json:"operator"`
	Value           string   `json:"value"`
	OperatorBetween string   `json:"operatorBetween"`
	Date            string   `json:"date,omitempty"`   //for Exact/Before/After
	Date2           string   `json:"date2,omitempty"`  //for Between
	Value2          string   `json:"value2,omitempty"` //upper end of a between on a number or day
	Values          []string `json:"values,omitempty"` //for Select/MultipleSelect
}

// UnmarshalJSON reads a value sent as a list, as filters for a multiple
// choice can be, into Values. Any other value is read as text.
func (f *Filter) UnmarshalJSON(data []byte) error {
	type plain Filter
	var raw struct {
		plain
		Value  json.RawMessage `json:"value"`
		Value2 json.RawMessage `json:"value2"`
	}

	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}

	*f = Filter(raw.plain)

	second := bytes.TrimSpace(raw.Value2)
	switch {
	case len(second) == 0 || bytes.Equal(second, []byte("null")):
	case second[0] == '"':
		if err := json.Unmarshal(second, &f.Value2); err != nil {
			return err
		}
	default:
		f.Value2 = string(second)
	}

	value := bytes.TrimSpace(raw.Value)
	switch {
	case len(value) == 0 || bytes.Equal(value, []byte("null")):
		f.Value = ""

	case value[0] == '[':
		var list []any
		if err := json.Unmarshal(value, &list); err != nil {
			return err
		}

		f.Value = ""
		if len(f.Values) == 0 {
			for _, v := range list {
				f.Values = append(f.Values, fmt.Sprint(v))
			}
		}

	case value[0] == '"':
		return json.Unmarshal(value, &f.Value)

	default:
		f.Value = string(value)
	}

	return nil
}

type FilterGroup struct {
	Filters        []Filter `json:"filters"`
	RelationToNext *string  `json:"relationToNext"` // null-safe
}

type SortParam struct {
	Field     string `json:"field"`
	Direction string `json:"direction"`
}

type FilterPayload struct {
	Groups      []FilterGroup `json:"groups"`
	FlatFilters []Filter      `json:"flatFilters"` // optional - if no groups
	Page        int           `json:"page,omitempty"`
	Limit       int           `json:"limit,omitempty"`
	Sort        []SortParam   `json:"sort,omitempty"`
	Timezone    string        `json:"timezone,omitempty"`
	// PickFor names the link field a picker lists the rows for, so it lists
	// only those the field may link to.
	PickFor *FilterPick `json:"pick_for,omitempty"`
}

type FilterPick struct {
	TableID string `json:"table_id"`
	Field   string `json:"field"`
}

type FormulaArg struct {
	Type  string `json:"type"`
	Value string `json:"value"`
}

// FormulaSourceMaxLength caps an advanced formula's text.
const FormulaSourceMaxLength = 4000

// FormulaSpec is a calculation field's formula: a function over Args, or,
// when Type is "expression", an advanced formula in Source whose [references]
// name fields by their internal names.
type FormulaSpec struct {
	Type   string       `json:"type,omitempty"`
	Source string       `json:"source,omitempty"`
	Name   string       `json:"name,omitempty"`
	Args   []FormulaArg `json:"args,omitempty"`
}

func (f FormulaSpec) IsValid() bool {
	switch f.Type {
	case "":
		return f.Name != ""
	case "expression":
		source := strings.TrimSpace(f.Source)
		return source != "" && utf8.RuneCountInString(source) <= FormulaSourceMaxLength
	case FormulaRollup:
		_, ok := f.Rollup()
		return ok
	default:
		return false
	}
}

type ProjectFileMetadata struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Size int64  `json:"size"`
	Type string `json:"type"`
	URL  string `json:"url"`
}

type WorkspaceAttachment struct {
	ID          string `json:"id"`
	WorkspaceID string `json:"workspace_id"`
	TableID     string `json:"table_id"`
	FieldID     string `json:"field_id"`
	TaskID      string `json:"task_id"`
	UserID      string `json:"user_id"`
	Name        string `json:"name"`
	Size        int64  `json:"size"`
	MimeType    string `json:"mime_type"`
	Width       int    `json:"width"`
	Height      int    `json:"height"`
	StorageID   string `json:"storage_id,omitempty"`
	CreatedAt   int64  `json:"created_at"`
	UpdatedAt   int64  `json:"updated_at"`
	DeletedAt   int64  `json:"deleted_at"`
}

// AttachmentCopier copies the file behind an attachment to the place of
// another, and removes such a copy when what it was made for is not kept.
type AttachmentCopier interface {
	CopyAttachmentFile(ctx context.Context, from, to WorkspaceAttachment) error
	RemoveAttachmentFile(ctx context.Context, attachment WorkspaceAttachment)
}

type SavedFilterInfo struct {
	ID             string `json:"id"`
	FilterID       string `json:"filter_id"`
	Name           string `json:"name"`
	IsPrivate      bool   `json:"is_private"`
	IsActive       bool   `json:"is_active"`
	CreatedAt      int64  `json:"created_at"`
	UserID         string `json:"user_id,omitempty"`
	ViewID         string `json:"view_id,omitempty"`
	TableID        string `json:"table_id,omitempty"`
	FilterSettings string `json:"-"`
}

type UserTimezone struct {
	AutomaticTimezone    string `json:"automaticTimezone"`
	ManualTimezone       string `json:"manualTimezone"`
	UseAutomaticTimezone bool   `json:"useAutomaticTimezone"`
}

type SavedFilterWithPayload struct {
	SavedFilterInfo
	Filters *FilterPayload `json:"filters,omitempty"`
}

type CreateFieldParams struct {
	WorkspaceID                   string
	TableID                       string
	FieldName                     string
	FieldType                     string
	SQLFieldType                  string
	LinkedTableID                 string
	UserID                        string
	SelectedType                  string
	LinkBothDirections            bool
	FieldNameInSecondTable        string
	FieldNameDisplay              string
	FieldNameInSecondTableDisplay string
	HeaderUsage                   string
	Formula                       *FormulaSpec
	// Pre-generated IDs (set by app layer before calling store)
	MainFieldID                 string
	SecondFieldID               string
	LinkTableID                 string
	SecondLinkID                string
	LinkTablePhysicalName       string
	SecondLinkTablePhysicalName string
	SingleSelectTableID         string
	SingleSelectPhysicalName    string
	LinkViewID                  string
	SecondLinkViewID            string
}

// DeleteCascade describes one cleanup operation that must run alongside a task delete.
type DeleteCascade struct {
	TableName      string // physical table name to update
	FieldName      string // if set: NULL out this column (single-select)
	JunctionColumn string // junction column to filter: "parent_table_item_id" or "table_item_id"
}

type KanbanStatusOption struct {
	ID         string
	Name       string
	Color      string
	StatusType string
}

const (
	FormAfterSubmitGrid = "grid"
	FormAfterSubmitLink = "link"
)

type WorkspaceForm struct {
	ID            string `json:"id"`
	WorkspaceID   string `json:"workspace_id"`
	TableID       string `json:"table_id"`
	Name          string `json:"name"`
	Title         string `json:"title"`
	Description   string `json:"description"`
	CoverImage    string `json:"cover_image"`
	CoverPosition int    `json:"cover_position"`
	Logo          string `json:"logo"`
	AccentColor   string `json:"accent_color"`
	// SuccessMessage thanks whoever sent the form in place of the usual
	// words. AfterSubmit then takes them on: to the form's table
	// (FormAfterSubmitGrid), to RedirectURL (FormAfterSubmitLink), or nowhere.
	SuccessMessage string `json:"success_message"`
	AfterSubmit    string `json:"after_submit"`
	RedirectURL    string `json:"redirect_url"`
	PublicToken    string `json:"public_token"`
	Active         bool   `json:"active"`
	CreatedBy      string `json:"created_by"`
	CreatedAt      int64  `json:"created_at"`
	UpdatedAt      int64  `json:"updated_at"`
}

// VisibilityRule shows a form field only while the field named by
// TriggerField has a value that meets it. Value is unused by is_empty and
// is_not_empty.
type VisibilityRule struct {
	TriggerField string `json:"trigger_field"`
	Operator     string `json:"operator"`
	Value        string `json:"value"`
}

type WorkspaceFormField struct {
	ID             string `json:"id"`
	FormID         string `json:"form_id"`
	HeaderID       string `json:"header_id"`
	HeaderName     string `json:"header_name"`
	Label          string `json:"label"`
	Placeholder    string `json:"placeholder"`
	Description    string `json:"description"`
	Required       bool   `json:"required"`
	Visible        bool   `json:"visible"`
	SortOrder      int    `json:"sort_order"`
	ColumnPosition string `json:"column_position,omitempty"`
	// A hidden or read-only field always answers its default, written as a
	// submitted answer is.
	DefaultValue string `json:"default_value"`
	ReadOnly     bool   `json:"read_only"`

	VisibilityRule *VisibilityRule `json:"visibility_rule"`

	// Read from the table's field and its link, not stored with the form.
	FieldType     string `json:"field_type,omitempty"`
	LinkedID      string `json:"linked_id,omitempty"`
	SingleSelect  bool   `json:"single_select,omitempty"`
	SingleLink    bool   `json:"single_link,omitempty"`
	ParentTableID string `json:"parent_table_id,omitempty"`
	DisplayName   string `json:"display_name,omitempty"`
	// The form works a calculation out from the other answers and never sends
	// it.
	Formula      *FormulaSpec     `json:"formula,omitempty"`
	DefaultItems []FormLinkedItem `json:"default_items,omitempty"`
}

type WorkspaceFormWithFields struct {
	WorkspaceForm
	Fields []WorkspaceFormField `json:"fields"`
	// LinkTables are the tables a master link field may name, for the
	// builder's default picker; empty outside the builder.
	LinkTables []FormLinkTable `json:"link_tables,omitempty"`
}

type WorkspaceFormRequest struct {
	Form   WorkspaceForm        `json:"form"`
	Fields []WorkspaceFormField `json:"fields"`
}

// LinkTables fills a master link field's picker; it is empty unless the form
// shows such a field.
type PublicForm struct {
	WorkspaceFormWithFields
	LinkTables []FormLinkTable `json:"link_tables"`
	CanSubmit  bool            `json:"can_submit"`
	// GridViewID is the grid of the form's table a form that opens it goes
	// to once sent.
	GridViewID string `json:"grid_view_id,omitempty"`
}

type FormMember struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Lastname string `json:"lastname"`
	Photo    string `json:"photo"`
}

type FormLinkTable struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	DisplayName string `json:"display_name,omitempty"`
}

type FormLinkedItem struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Color string `json:"color,omitempty"`
}

type LinkedItemsResponse struct {
	Items   []FormLinkedItem `json:"items"`
	HasMore bool             `json:"has_more"`
}

type FormValue struct {
	Name  string `json:"name"`
	Value any    `json:"value"`
}

type FormSubmitRequest struct {
	Fields   []FormValue `json:"fields"`
	Honeypot string      `json:"honeypot"`
}

type FormTask struct {
	ID          string
	CreatedBy   string
	CreatedAt   int64
	Values      map[string]any
	Links       map[string][]string
	Selects     map[string]string
	Attachments []WorkspaceAttachment
	LocksRow    bool
	// LockedFields are locked with the row when LocksRow is set.
	LockedFields []string
}

const (
	FormImageCover = "cover"
	FormImageLogo  = "logo"
)

type WorkspaceFormSubmission struct {
	ID            string      `json:"id"`
	FormID        string      `json:"form_id"`
	TaskID        string      `json:"task_id"`
	SubmittedBy   string      `json:"submitted_by"`
	SubmittedAt   int64       `json:"submitted_at"`
	SubmitterInfo *FormMember `json:"submitter_info,omitempty"`
	// Row is the row the submission made as it is now, left out when it was
	// deleted or the user may not see it.
	Row map[string]any `json:"row,omitempty"`
}

// FormSubmissionsFilter keeps the submissions sent from From until before To,
// in unix seconds; zero leaves that end open. When Access narrows the table
// named TableName, it keeps only those whose row the user may see there.
type FormSubmissionsFilter struct {
	From      int64
	To        int64
	TableName string
	Access    SQLFilter
}

// FormSubmissionsPage carries the form's fields and link too, for a member
// who sees the submissions but may not open the form's builder.
type FormSubmissionsPage struct {
	Items       []WorkspaceFormSubmission `json:"items"`
	Total       int                       `json:"total"`
	Fields      []WorkspaceFormField      `json:"fields"`
	PublicToken string                    `json:"public_token"`
}

type WorkspaceApp struct {
	ID             string                `json:"id"`
	WorkspaceID    string                `json:"workspace_id"`
	Name           string                `json:"name"`
	Description    string                `json:"description"`
	CoverImage     string                `json:"cover_image"`
	CoverPosition  int                   `json:"cover_position"`
	Logo           string                `json:"logo"`
	AccentColor    string                `json:"accent_color"`
	PublicToken    string                `json:"public_token"`
	Active         bool                  `json:"active"`
	SuccessMessage *string               `json:"success_message"`
	CreatedBy      string                `json:"created_by"`
	CreatedAt      int64                 `json:"created_at"`
	UpdatedAt      int64                 `json:"updated_at"`
	Sections       []WorkspaceAppSection `json:"sections,omitempty"`
	Members        []WorkspaceMember     `json:"members,omitempty"`
	LinkTables     []FormLinkTable       `json:"link_tables,omitempty"`
	// AccessIncomplete marks an app the viewer cannot submit because a part
	// they may use depends on a part their roles keep from them.
	AccessIncomplete bool `json:"access_incomplete,omitempty"`
	// TableRules are the rules of the app's tables and of the tables marked
	// as their lines.
	TableRules []WorkspaceTableRules `json:"-"`
}

type TableFieldInfo struct {
	Name        string `json:"name"`
	DisplayName string `json:"display_name"`
	FieldType   string `json:"field_type"`
}

type AggregationRule struct {
	TargetField     string `json:"target_field"`
	SourceSectionID string `json:"source_section_id"`
	SourceField     string `json:"source_field"`
	Op              string `json:"op"`
}

// WorkspaceAppSection is a part of an app on one table. Its NameFill*,
// AggregationRules and AutoNumber* fields, and its fields' FetchFrom*, show
// the rules of its table, which the app page previews; they are not stored.
type WorkspaceAppSection struct {
	ID                string                     `json:"id"`
	AppID             string                     `json:"app_id"`
	WorkspaceID       string                     `json:"workspace_id"`
	TableID           string                     `json:"table_id"`
	TableDisplayName  string                     `json:"table_display_name,omitempty"`
	Name              string                     `json:"name"`
	NameFillSectionID string                     `json:"name_fill_section_id,omitempty"`
	NameFillField     string                     `json:"name_fill_field,omitempty"`
	AggregationRules  []AggregationRule          `json:"aggregation_rules,omitempty"`
	AutoNumberEnabled bool                       `json:"auto_number_enabled,omitempty"`
	AutoNumberField   string                     `json:"auto_number_field,omitempty"`
	AutoNumberPrefix  string                     `json:"auto_number_prefix,omitempty"`
	AutoNumberPadding int                        `json:"auto_number_padding,omitempty"`
	DisplayMode       string                     `json:"display_mode,omitempty"`
	SectionType       string                     `json:"section_type"`
	SortOrder         int                        `json:"sort_order"`
	AllowCreate       bool                       `json:"allow_create"`
	AllowEdit         bool                       `json:"allow_edit"`
	Columns           int                        `json:"columns"`
	CreatedAt         int64                      `json:"created_at"`
	HasSubmissions    bool                       `json:"has_submissions"`
	Fields            []WorkspaceAppSectionField `json:"fields,omitempty"`
	// NewRowStatuses are the statuses the viewer may give a row the section
	// adds; nil when their role does not limit status moves.
	NewRowStatuses *[]string `json:"new_row_statuses,omitempty"`
	// LinesOfTableID and LinesLinkField are set when the section's table
	// holds the lines of that table, through that link field.
	LinesOfTableID string `json:"lines_of_table_id,omitempty"`
	LinesLinkField string `json:"lines_link_field,omitempty"`
}

type WorkspaceAppSectionField struct {
	ID               string             `json:"id"`
	SectionID        string             `json:"section_id"`
	HeaderName       string             `json:"header_name"`
	Label            string             `json:"label"`
	Placeholder      string             `json:"placeholder"`
	Description      string             `json:"description"`
	Required         bool               `json:"required"`
	Visible          bool               `json:"visible"`
	SortOrder        int                `json:"sort_order"`
	ColumnPosition   int                `json:"column_position"`
	FieldType        string             `json:"field_type"`
	LinkedID         string             `json:"linked_id"`
	ParentTableID    string             `json:"parent_table_id"`
	SingleSelect     bool               `json:"single_select"`
	WorkspaceFieldID string             `json:"workspace_field_id,omitempty"`
	Formula          interface{}        `json:"formula,omitempty"`
	FetchFromField   string             `json:"fetch_from_field,omitempty"`
	FetchFromCol     string             `json:"fetch_from_col,omitempty"`
	TableColumn      bool               `json:"table_column"`
	ColumnWidth      int                `json:"column_width,omitempty"`
	VisibilityRule   *AppVisibilityRule `json:"visibility_rule,omitempty"`
	// DefaultValue fills an empty field: AppFieldDefaultToday for a date.
	DefaultValue string `json:"default_value,omitempty"`
	// ReadOnly is set for the user reading the app: their role may see the
	// field but not change it. It is not stored.
	ReadOnly bool `json:"read_only,omitempty"`
	// SetFormula is the formula the table's rules set the field from, which
	// the app previews; it is not stored.
	SetFormula *FormulaSpec `json:"set_formula,omitempty"`
	// DisplayName is the table field's name, which names the field when its
	// label is left empty; it is not stored.
	DisplayName string `json:"display_name,omitempty"`
}

// AppFieldDefaultToday fills a date field with the day the app is filled in.
const AppFieldDefaultToday = "today"

// AppVisibilityRule makes an app field's Required flag depend on other
// fields: one condition, or several Conditions joined by Combinator ("and"
// unless "or"), in which case the single condition is unused.
type AppVisibilityRule struct {
	TriggerField string                `json:"trigger_field,omitempty"`
	Operator     string                `json:"operator,omitempty"`
	Value        string                `json:"value,omitempty"`
	Conditions   []VisibilityCondition `json:"conditions,omitempty"`
	Combinator   string                `json:"combinator,omitempty"`
}

type VisibilityCondition struct {
	TriggerField string `json:"trigger_field"`
	Operator     string `json:"operator"`
	Value        string `json:"value,omitempty"`
}

type WorkspaceAppSession struct {
	ID            string          `json:"id"`
	AppID         string          `json:"app_id"`
	SubmittedBy   string          `json:"submitted_by"`
	SubmittedAt   int64           `json:"submitted_at"`
	SubmitterInfo json.RawMessage `json:"submitter_info,omitempty"`
	// Title is the Name of the session's main record, when the reader sees it.
	Title string `json:"title,omitempty"`
}

// AppSessionScope is an app section whose rows a viewer sees: the rows of
// TableName that Rows matches. A list section's rows are the records it
// picked.
type AppSessionScope struct {
	SectionID string
	TableName string
	Rows      SQLFilter
	Picked    bool
}

type WorkspaceAppSubmission struct {
	ID            string          `json:"id"`
	SessionID     string          `json:"session_id"`
	AppID         string          `json:"app_id"`
	SectionID     string          `json:"section_id"`
	TaskID        string          `json:"task_id"`
	ParentTaskID  string          `json:"parent_task_id"`
	SubmittedBy   string          `json:"submitted_by"`
	SubmittedAt   int64           `json:"submitted_at"`
	SubmitterInfo json.RawMessage `json:"submitter_info,omitempty"`
}

type WorkspaceAppSubmissionLink struct {
	ID          string `json:"id"`
	SessionID   string `json:"session_id"`
	AppID       string `json:"app_id"`
	SectionID   string `json:"section_id"`
	WorkspaceID string `json:"workspace_id"`
	TableID     string `json:"table_id"`
	RecordID    string `json:"record_id"`
	CreatedAt   int64  `json:"created_at"`
}

type SessionDetailLinkedItem struct {
	RecordID    string `json:"record_id"`
	Name        string `json:"name"`
	WorkspaceID string `json:"workspace_id"`
	TableID     string `json:"table_id"`
}

type SessionDetailSection struct {
	SectionID   string                     `json:"section_id"`
	SectionName string                     `json:"section_name"`
	SectionType string                     `json:"section_type"`
	WorkspaceID string                     `json:"workspace_id"`
	TableID     string                     `json:"table_id"`
	Headers     []WorkspaceAppSectionField `json:"headers,omitempty"`
	Tasks       []map[string]interface{}   `json:"tasks,omitempty"`
	LinkedItems []SessionDetailLinkedItem  `json:"linked_items,omitempty"`
}

type SessionDetail struct {
	SessionID string                 `json:"session_id"`
	Sections  []SessionDetailSection `json:"sections"`
}

type AppSubmitRequest struct {
	Sections []AppSectionSubmit `json:"sections"`
	Honeypot string             `json:"honeypot,omitempty"`
}

type AppSectionSubmit struct {
	SectionID   string                 `json:"section_id"`
	TableID     string                 `json:"table_id"`
	WorkspaceID string                 `json:"workspace_id"`
	Fields      map[string]interface{} `json:"fields"`
	LinkedItems []string               `json:"linked_items,omitempty"`
}
