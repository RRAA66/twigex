// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

import { computed, nextTick, reactive, ref, watch } from "vue";
import { t } from "@/i18n/index.js";
import appService from "@/services/appService";
import workspaceService from "@/services/workspaceService";
import { useAlertStore } from "@/store/alerts";
import { extractErrorMessage } from "@/utils/errors";

// visibility_rule's inner keys are NOT auto-converted by the generic
// snake_case<->camelCase field mapping below (that only ever renames the
// field's OWN key, not an object's nested keys) — these two converters are
// required, not cosmetic: the backend's VisibilityRule struct is tagged
// trigger_field/operator/value/conditions/combinator, and Go's JSON
// unmarshal does not fold "triggerField" onto "trigger_field" (case-folding
// doesn't cross a naming-convention boundary like that), so a rule saved
// without this conversion would silently keep an empty TriggerField in the
// database — no error, just a condition that never matches.
export function visibilityRuleFromApi(r) {
    if (!r) return null;
    if (Array.isArray(r.conditions) && r.conditions.length) {
        return {
            combinator: r.combinator || "and",
            conditions: r.conditions.map((c) => ({
                triggerField: c.trigger_field || "",
                operator: c.operator || "equals",
                value: c.value || "",
            })),
        };
    }

    return {
        triggerField: r.trigger_field || "",
        operator: r.operator || "equals",
        value: r.value || "",
    };
}

export function visibilityRuleToApi(r) {
    if (!r) return null;
    if (Array.isArray(r.conditions) && r.conditions.length) {
        return {
            combinator: r.combinator || "and",
            conditions: r.conditions.map((c) => ({
                trigger_field: c.triggerField || "",
                operator: c.operator || "equals",
                value: c.value || "",
            })),
        };
    }

    return {
        trigger_field: r.triggerField || "",
        operator: r.operator || "equals",
        value: r.value || "",
    };
}

// Maps one API section response into the builder's internal camelCase shape
// used throughout AppBuilderView.vue — shared by loadApps/saveApp/
// loadAppWithSections, which each carried their own copy of this mapping
// before this extraction.
function mapSectionFromApi(s) {
    return {
        ...s,
        sectionType: s.section_type || "form",
        permLevel: s.perm_level || 0,
        tableId: s.table_id,
        tableName: s.table_display_name || s.name,
        nameFillSectionId: s.name_fill_section_id || "",
        nameFillField: s.name_fill_field || "",
        aggregationRules: s.aggregation_rules || [],
        autoNumberEnabled: !!s.auto_number_enabled,
        autoNumberField: s.auto_number_field || "",
        autoNumberPrefix: s.auto_number_prefix || "",
        autoNumberPadding: s.auto_number_padding || 4,
        displayMode: s.display_mode || "vertical",
        hasSubmissions: s.has_submissions || false,
        views: [],
        fields: (s.fields || []).map((f) => ({
            headerId: f.header_name,
            name: f.header_name,
            label: f.label,
            placeholder: f.placeholder,
            required: f.required,
            columnWidth: ["full", "left", "right"][f.column_position] || "full",
            visible: f.visible,
            fieldType: f.field_type || "text",
            linkedId: f.linked_id || "",
            parentTableId: f.parent_table_id || "",
            singleSelect: Boolean(f.single_select),
            fetchFromField: f.fetch_from_field || "",
            fetchFromCol: f.fetch_from_col || "",
            formula: f.formula || null,
            tableColumn: f.table_column !== undefined ? !!f.table_column : true,
            // Repeating-table column width in px; distinct from columnWidth
            // above (that's the single-row form layout's full/left/right
            // position, an unrelated concept despite the similar name).
            columnWidthPx: f.column_width || 0,
            visibilityRule: visibilityRuleFromApi(f.visibility_rule),
        })),
    };
}

// App Builder's app list/CRUD, section CRUD, and available-table loading —
// extracted from AppBuilderView.vue. workspaceId/appId are the route's
// reactive params; sessionsCount lets changeSectionType warn before a type
// change that could affect existing submissions, without this composable
// needing to own session-loading itself (that's useAppSubmissionsTab's job).
export function useAppBuilder(workspaceId, appId, router, sessionsCount) {
    const alertStore = useAlertStore();

    const apps = ref([]);
    const activeTab = ref("build");
    const linkCopied = ref(false);
    const savePending = ref(false);
    const fieldExpandRequest = reactive({}); // sectionId → fieldHeaderId to force-expand
    const nameFillErrors = reactive({}); // sectionId → bool, show inline error on auto-fill
    const availableTables = ref([]);
    const loadingTables = ref(false);
    const expandedWorkspaces = ref(new Set());
    const previewMembers = ref([]);
    const typeChangeConfirm = reactive({ show: false, sectionId: "", newType: "" });

    const currentApp = computed(
        () => apps.value.find((a) => a.id === appId.value) || { name: "", sections: [] },
    );

    const visibleSections = computed(() =>
        currentApp.value.sections.filter((s) => s.fields.some((f) => f.visible)),
    );

    const tabs = computed(() => [
        { key: "build", label: t.value("projects.app_builder.tab_build") },
        { key: "preview", label: t.value("projects.app_builder.tab_preview") },
        { key: "submissions", label: t.value("projects.app_builder.tab_submissions") },
        { key: "settings", label: t.value("projects.app_builder.tab_settings") },
    ]);

    async function loadApps() {
        if (!workspaceId.value) return;
        try {
            const res = await appService.getWorkspaceApps(workspaceId.value);
            const prev = apps.value;

            apps.value = (res?.data || []).map((a) => {
                const existing = prev.find((x) => x.id === a.id);

                return {
                    ...a,
                    requireLogin: a.requires_login,
                    accessMode: a.access_mode || "workspace",
                    // Preserve sections already loaded by loadAppWithSections so a slow
                    // list response can't overwrite the fully-detailed sections.
                    sections: existing?.sections?.length
                        ? existing.sections
                        : (a.sections || []).map(mapSectionFromApi),
                };
            });
        } catch (err) {
            alertStore.showError(extractErrorMessage(err));
        }
    }

    async function createApp() {
        try {
            const res = await appService.createWorkspaceApp(workspaceId.value, {
                name: t.value("projects.app_builder.untitled"),
                description: "",
                requires_login: false,
                accent_color: "#4F46E5",
                sections: [],
            });
            const created = {
                ...res.data,
                requireLogin: res.data.requires_login,
                accessMode: res.data.access_mode || "workspace",
                sections: [],
            };

            apps.value.push(created);
            router.push({
                name: "app-builder",
                params: { id: workspaceId.value, appId: created.id },
            });
        } catch (err) {
            alertStore.showError(extractErrorMessage(err));
        }
    }

    async function saveApp() {
        const app = apps.value.find((a) => a.id === appId.value);

        if (!app || savePending.value) return;
        // Validate: if the name field is hidden, auto-fill or auto-number must be configured.
        for (const s of app.sections) {
            const nameField = s.fields.find((f) => f.name === "name");

            if (!nameField || nameField.visible) continue;
            const autoFillConfigured = s.nameFillSectionId && s.nameFillField;
            const autoNumberConfigured = s.autoNumberEnabled && s.autoNumberField;

            if (!autoFillConfigured && !autoNumberConfigured) {
                nameFillErrors[s.id] = true;
                fieldExpandRequest[s.id] = "name";
                nextTick(() => {
                    delete fieldExpandRequest[s.id];
                }); // reset so it can re-trigger next save
                alertStore.showError(
                    `Section "${s.tableName}": Name field is hidden — configure "Auto-fill from" or enable Auto-number.`,
                );

                return;
            }
        }

        savePending.value = true;
        try {
            const payload = {
                name: app.name,
                description: app.description || "",
                requires_login: !!app.requireLogin,
                access_mode: app.accessMode || "workspace",
                accent_color: app.accentColor || app.accent_color || "#4F46E5",
                active: true,
                success_message: app.success_message || null,
                sections: app.sections.map((s, si) => ({
                    id: s.id || "",
                    table_id: s.tableId,
                    workspace_id: s.workspaceId || workspaceId.value,
                    name: s.tableName,
                    section_type: s.sectionType,
                    perm_level: s.permLevel || 0,
                    sort_order: si,
                    allow_create: true,
                    allow_edit: false,
                    allow_delete: false,
                    columns: 1,
                    name_fill_section_id: s.nameFillSectionId || "",
                    name_fill_field: s.nameFillField || "",
                    aggregation_rules: s.aggregationRules || [],
                    auto_number_enabled: !!s.autoNumberEnabled,
                    auto_number_field: s.autoNumberField || "",
                    auto_number_prefix: s.autoNumberPrefix || "",
                    auto_number_padding: s.autoNumberPadding || 4,
                    display_mode: s.displayMode || "vertical",
                    fields: s.fields.map((f, fi) => ({
                        id: f.id || "",
                        header_name: f.name,
                        label: f.label,
                        placeholder: f.placeholder || "",
                        required: !!f.required,
                        visible: !!f.visible,
                        sort_order: fi,
                        column_position: { full: 0, left: 1, right: 2 }[f.columnWidth] ?? 0,
                        fetch_from_field: f.fetchFromField || "",
                        fetch_from_col: f.fetchFromCol || "",
                        table_column: f.tableColumn !== false,
                        column_width: f.columnWidthPx || 0,
                        visibility_rule: visibilityRuleToApi(f.visibilityRule),
                    })),
                })),
            };
            const res = await appService.updateWorkspaceApp(workspaceId.value, app.id, payload);
            const idx = apps.value.findIndex((a) => a.id === app.id);

            if (idx !== -1) {
                const a = res.data;

                apps.value[idx] = {
                    ...apps.value[idx],
                    ...a,
                    requireLogin: a.requires_login,
                    accessMode: a.access_mode || "workspace",
                    sections: (a.sections || []).map(mapSectionFromApi),
                };
            }

            alertStore.showSuccess(t.value("projects.app_builder.saved"));
        } catch (err) {
            alertStore.showError(extractErrorMessage(err));
        } finally {
            savePending.value = false;
        }
    }

    async function deleteApp(id) {
        try {
            await appService.deleteWorkspaceApp(workspaceId.value, id);
            apps.value = apps.value.filter((a) => a.id !== id);
        } catch (err) {
            alertStore.showError(extractErrorMessage(err));
        }
    }

    function copyPublicLink() {
        const token = currentApp.value?.public_token;

        if (!token) return;
        navigator.clipboard.writeText(`${window.location.origin}/app/${token}`).then(() => {
            linkCopied.value = true;
            setTimeout(() => {
                linkCopied.value = false;
            }, 2000);
        });
    }

    async function loadAppWithSections(id) {
        if (!id || !workspaceId.value) return;
        try {
            const res = await appService.getWorkspaceApp(workspaceId.value, id);

            if (!res?.data) return;
            const a = res.data;
            const idx = apps.value.findIndex((x) => x.id === id);
            const mapped = {
                ...(idx !== -1 ? apps.value[idx] : a),
                ...a,
                requireLogin: a.requires_login,
                accessMode: a.access_mode || "workspace",
                sections: (a.sections || []).map(mapSectionFromApi),
            };

            if (idx !== -1) apps.value[idx] = mapped;
            else apps.value.push(mapped);
        } catch (err) {
            alertStore.showError(extractErrorMessage(err));
        }
    }

    async function loadTables() {
        if (!workspaceId.value) return;
        loadingTables.value = true;
        try {
            const res = await appService.getAllTablesForUser(workspaceId.value);

            availableTables.value = (res?.data || [])
                .filter((tbl) => tbl.id)
                .map((tbl) => ({
                    id: tbl.id,
                    name: tbl.name,
                    displayName: tbl.display_name?.String || tbl.display_name || tbl.name,
                    workspaceId: tbl.workspace_id,
                    workspaceName: tbl.workspace_name || "",
                    linked: !!tbl.linked,
                    singleSelect: !!tbl.single_select,
                    headers: (tbl.headers || []).filter(
                        (h) =>
                            ![
                                "id",
                                "created_at",
                                "updated_at",
                                "deleted_at",
                                "created_by",
                            ].includes(h.name) &&
                            (h.header_usage || "").toLowerCase() !== "calculations",
                    ),
                    views: (tbl.options || [])
                        .filter((v) => v.id && v.name)
                        .map((v) => ({
                            id: v.id,
                            name: v.name,
                            viewType: v.view_type,
                            order: v.order ? JSON.parse(v.order) : [],
                        })),
                }));
        } catch (err) {
            alertStore.showError(extractErrorMessage(err));
        } finally {
            loadingTables.value = false;
        }
    }

    const sectionTableGroups = computed(() => {
        const groups = {};

        availableTables.value
            .filter((tbl) => !tbl.linked && !tbl.singleSelect)
            .forEach((tbl) => {
                const ws =
                    tbl.workspaceName || t.value("projects.app_builder.workspace_default_name");

                if (!groups[ws]) groups[ws] = [];
                groups[ws].push(tbl);
            });

        return Object.entries(groups).map(([name, tables]) => ({ name, tables }));
    });

    function toggleWorkspaceGroup(name) {
        if (expandedWorkspaces.value.has(name)) {
            expandedWorkspaces.value.delete(name);
        } else {
            expandedWorkspaces.value.add(name);
        }

        expandedWorkspaces.value = new Set(expandedWorkspaces.value);
    }

    function isSectionAdded(tableId) {
        return currentApp.value.sections.some((s) => s.tableId === tableId);
    }

    function addSection(table) {
        const app = apps.value.find((a) => a.id === appId.value);

        if (!app || isSectionAdded(table.id)) return;
        app.sections.push({
            id: crypto.randomUUID(),
            tableId: table.id,
            workspaceId: table.workspaceId || workspaceId.value,
            workspaceName: table.workspaceName || "",
            tableName: table.displayName || table.name,
            sectionType: "form",
            permLevel: 0,
            views: table.views || [],
            fields: table.headers.map((h) => ({
                headerId: h.id || h.name,
                name: h.name,
                label: h.display_name?.String || h.display_name || h.name,
                placeholder: "",
                required: h.name === "name",
                columnWidth: "full",
                visible: true,
                fieldType: h.header_usage || "text",
                linkedId: h.linked_id || "",
                parentTableId: h.parent_table_id || h.table_data?.parent_table_id || "",
                singleSelect: Boolean(h.single_select || h.single_link),
            })),
        });
    }

    function onAutoNumberChange(sectionId, enabled, field, prefix, padding) {
        const app = apps.value.find((a) => a.id === appId.value);

        if (!app) return;
        const section = app.sections.find((s) => s.id === sectionId);

        if (!section) return;
        section.autoNumberEnabled = enabled;
        section.autoNumberField = field;
        section.autoNumberPrefix = prefix;
        section.autoNumberPadding = padding;
    }

    function onDisplayModeChange(sectionId, mode) {
        const app = apps.value.find((a) => a.id === appId.value);

        if (!app) return;
        const section = app.sections.find((s) => s.id === sectionId);

        if (!section) return;
        section.displayMode = mode;
    }

    function onTableColumnChange(sectionId, fieldHeaderName, value) {
        const app = apps.value.find((a) => a.id === appId.value);

        if (!app) return;
        const section = app.sections.find((s) => s.id === sectionId);

        if (!section) return;
        const field = section.fields.find((f) => f.name === fieldHeaderName);

        if (!field) return;
        field.tableColumn = value;
    }

    function onNameFillChange(sectionId, nameFillSectionId, nameFillField) {
        const app = apps.value.find((a) => a.id === appId.value);

        if (!app) return;
        const section = app.sections.find((s) => s.id === sectionId);

        if (!section) return;
        section.nameFillSectionId = nameFillSectionId;
        section.nameFillField = nameFillField;
    }

    // targetField: field in form section being aggregated into
    // rule: { source_section_id, source_field, op } or null to clear
    function onAggRuleChange(sectionId, targetField, rule) {
        const app = apps.value.find((a) => a.id === appId.value);

        if (!app) return;
        const section = app.sections.find((s) => s.id === sectionId);

        if (!section) return;
        const rules = (section.aggregationRules || []).filter(
            (r) => r.target_field !== targetField,
        );

        if (rule) rules.push({ target_field: targetField, ...rule });
        section.aggregationRules = rules;
    }

    function onFetchFromChange(sectionId, fieldHeaderName, fromField, fromCol) {
        const app = apps.value.find((a) => a.id === appId.value);

        if (!app) return;
        const section = app.sections.find((s) => s.id === sectionId);

        if (!section) return;
        const field = (section.fields || []).find((f) => f.name === fieldHeaderName);

        if (!field) return;
        field.fetchFromField = fromField;
        field.fetchFromCol = fromCol;
    }

    function removeSection(sectionId) {
        const app = apps.value.find((a) => a.id === appId.value);

        if (!app) return;
        const section = app.sections.find((s) => s.id === sectionId);

        if (section?.hasSubmissions) return;
        app.sections = app.sections.filter((s) => s.id !== sectionId);
    }

    function changeSectionType(sectionId, newType) {
        const app = apps.value.find((a) => a.id === appId.value);
        const section = app?.sections.find((s) => s.id === sectionId);

        if (!section) return;
        if (section.hasSubmissions) return;
        // Warn if the app has been saved and sessions exist (submissions could be affected).
        if (section.sectionType !== newType && sessionsCount.value > 0) {
            typeChangeConfirm.show = true;
            typeChangeConfirm.sectionId = sectionId;
            typeChangeConfirm.newType = newType;

            return;
        }

        section.sectionType = newType;
    }

    function confirmTypeChange() {
        const app = apps.value.find((a) => a.id === appId.value);
        const section = app?.sections.find((s) => s.id === typeChangeConfirm.sectionId);

        if (section) section.sectionType = typeChangeConfirm.newType;
        typeChangeConfirm.show = false;
    }

    function changeSectionPermLevel(sectionId, level) {
        const app = apps.value.find((a) => a.id === appId.value);
        const section = app?.sections.find((s) => s.id === sectionId);

        if (section) section.permLevel = level;
    }

    function toggleField(sectionId, headerId) {
        const app = apps.value.find((a) => a.id === appId.value);
        const section = app?.sections.find((s) => s.id === sectionId);
        const field = section?.fields.find((f) => f.headerId === headerId);

        if (field) field.visible = !field.visible;
    }

    function updateField(sectionId, headerId, patch) {
        const app = apps.value.find((a) => a.id === appId.value);
        const section = app?.sections.find((s) => s.id === sectionId);
        const field = section?.fields.find((f) => f.headerId === headerId);

        if (field) Object.assign(field, patch);
    }

    function applyView(sectionId, viewOrder) {
        const app = apps.value.find((a) => a.id === appId.value);
        const section = app?.sections.find((s) => s.id === sectionId);

        if (!section || !viewOrder?.length) return;
        const orderMap = new Map(viewOrder.map((o, i) => [o.name, { ...o, idx: i }]));

        section.fields = section.fields
            .map((f) => {
                const o = orderMap.get(f.name);

                return o
                    ? { ...f, visible: o.visible !== false, label: o.display_name || f.label }
                    : f;
            })
            .sort((a, b) => {
                const ai = orderMap.get(a.name)?.idx ?? 999;
                const bi = orderMap.get(b.name)?.idx ?? 999;

                return ai - bi;
            });
    }

    function moveSection(sectionId, direction) {
        const app = apps.value.find((a) => a.id === appId.value);

        if (!app) return;
        const idx = app.sections.findIndex((s) => s.id === sectionId);
        const target = idx + direction;

        if (target < 0 || target >= app.sections.length) return;
        const sections = [...app.sections];

        [sections[idx], sections[target]] = [sections[target], sections[idx]];
        app.sections = sections;
    }

    async function loadPreviewMembers() {
        if (!workspaceId.value) return;
        try {
            const res = await workspaceService.searchWorkspaceMembers(
                workspaceId.value,
                "",
                100,
                0,
            );

            previewMembers.value = (res?.data || []).filter((m) => m?.id);
        } catch {
            /* non-fatal */
        }
    }

    watch(
        sectionTableGroups,
        (groups) => {
            if (groups.length && expandedWorkspaces.value.size === 0) {
                expandedWorkspaces.value = new Set(groups.map((g) => g.name));
            }
        },
        { immediate: true },
    );

    watch(
        workspaceId,
        (id) => {
            loadTables();
            if (id) loadPreviewMembers();
        },
        { immediate: true },
    );

    return {
        apps,
        activeTab,
        linkCopied,
        savePending,
        fieldExpandRequest,
        nameFillErrors,
        availableTables,
        loadingTables,
        expandedWorkspaces,
        previewMembers,
        typeChangeConfirm,
        currentApp,
        visibleSections,
        tabs,
        sectionTableGroups,
        loadApps,
        createApp,
        saveApp,
        deleteApp,
        copyPublicLink,
        loadAppWithSections,
        loadTables,
        toggleWorkspaceGroup,
        isSectionAdded,
        addSection,
        onAutoNumberChange,
        onDisplayModeChange,
        onTableColumnChange,
        onNameFillChange,
        onAggRuleChange,
        onFetchFromChange,
        removeSection,
        changeSectionType,
        confirmTypeChange,
        changeSectionPermLevel,
        toggleField,
        updateField,
        applyView,
        moveSection,
        loadPreviewMembers,
    };
}
