// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

import { computed, nextTick, reactive, ref, watch } from "vue";
import { t } from "@/i18n/index.js";
import appService from "@/services/appService";
import workspaceService from "@/services/workspaceService";
import { useAlertStore } from "@/store/alerts";
import { extractErrorMessage } from "@/utils/errors";
import { useLatestRequest } from "@/composables/useLatestRequest";
import { sectionLacksName } from "@/utils/projects/appSectionSync";

// The field mapping below renames only a field's own keys, and Go's JSON
// decoding does not match triggerField to trigger_field, so without these
// the rule would be saved empty.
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

function mapSectionFromApi(s) {
    return {
        ...s,
        sectionType: s.section_type || "form",
        tableId: s.table_id,
        workspaceId: s.workspace_id || "",
        tableName: s.table_display_name || s.name,
        // The heading the app page shows; the builder may rename it.
        title: s.name || s.table_display_name || "",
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
            displayName: f.display_name || "",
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
            // Repeating-table column width in px, unrelated to columnWidth's
            // full/left/right position.
            columnWidthPx: f.column_width || 0,
            visibilityRule: visibilityRuleFromApi(f.visibility_rule),
            defaultValue: f.default_value || "",
            setFormula: f.set_formula || null,
        })),
    };
}

// An emptied title falls back to the table's name.
function sectionTitle(section) {
    return (section.title || "").trim() || section.tableName;
}

function appFromApi(a) {
    return {
        ...a,
        sections: (a.sections || []).map(mapSectionFromApi),
    };
}

// The app being built in the shape the public app page loads, so the preview
// draws exactly what the page will. A section not saved yet has nothing for
// the public endpoints to answer with.
export function appDraft(app, workspaceId, members, tables, savedSectionIds = []) {
    return {
        name: app.name,
        description: app.description || "",
        accent_color: app.accentColor || app.accent_color,
        success_message: app.success_message || "",
        cover_image: app.cover_image || "",
        cover_position: app.cover_position ?? 50,
        logo: app.logo || "",
        workspace_id: workspaceId,
        members: members.map((user) => ({ user_info: user })),
        link_tables: tables
            .filter((table) => !table.linked && !table.singleSelect && !table.parentTableId)
            .map((table) => ({
                id: table.id,
                name: table.name,
                display_name: table.displayName,
            })),
        sections: app.sections.map((s) => ({
            id: s.id,
            unsaved: !savedSectionIds.includes(s.id),
            name: sectionTitle(s),
            section_type: s.sectionType,
            table_id: s.tableId,
            workspace_id: s.workspaceId || s.workspace_id || "",
            display_mode: s.displayMode || "vertical",
            aggregation_rules: s.aggregationRules || [],
            name_fill_section_id: s.nameFillSectionId || "",
            name_fill_field: s.nameFillField || "",
            auto_number_field: s.autoNumberEnabled ? s.autoNumberField : "",
            auto_number_prefix: s.autoNumberPrefix || "",
            auto_number_padding: s.autoNumberPadding || 4,
            fields: s.fields.map((f) => ({
                header_name: f.name,
                label: f.label,
                placeholder: f.placeholder || "",
                required: !!f.required,
                visible: !!f.visible,
                column_position: { full: 0, left: 1, right: 2 }[f.columnWidth] ?? 0,
                field_type: f.fieldType,
                linked_id: f.linkedId || "",
                parent_table_id: f.parentTableId || "",
                single_select: Boolean(f.singleSelect),
                formula: f.formula || null,
                fetch_from_field: f.fetchFromField || "",
                fetch_from_col: f.fetchFromCol || "",
                table_column: f.tableColumn !== false,
                column_width: f.columnWidthPx || 0,
                visibility_rule: visibilityRuleToApi(f.visibilityRule),
                default_value: f.defaultValue || "",
                read_only: !!f.setFormula,
                set_formula: f.setFormula || null,
            })),
        })),
    };
}

function appPayload(app, workspaceId) {
    return {
        name: app.name,
        description: app.description || "",
        accent_color: app.accentColor || app.accent_color || "#4F46E5",
        active: true,
        success_message: app.success_message || null,
        sections: app.sections.map((s, si) => ({
            id: s.id || "",
            table_id: s.tableId,
            workspace_id: s.workspaceId || workspaceId,
            name: sectionTitle(s),
            section_type: s.sectionType,
            sort_order: si,
            allow_create: true,
            allow_edit: false,
            columns: 1,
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
                table_column: f.tableColumn !== false,
                column_width: f.columnWidthPx || 0,
                visibility_rule: visibilityRuleToApi(f.visibilityRule),
                default_value: f.defaultValue || "",
            })),
        })),
    };
}

// The server sends a table's display name as a nullable SQL string.
function displayNameText(value) {
    if (typeof value === "string") return value;

    return value?.String || "";
}

function viewOrder(order) {
    if (!order) return [];
    try {
        const parsed = JSON.parse(order);

        return Array.isArray(parsed) ? parsed : [];
    } catch {
        return [];
    }
}

// The route id of an app not created yet: the server creates it on the first
// save, so leaving it unsaved leaves nothing behind.
export const NEW_APP_ID = "new";

function blankApp() {
    return appFromApi({
        name: t.value("projects.app_builder.untitled"),
        description: "",
        accent_color: "#4F46E5",
        sections: [],
    });
}

export function useAppBuilder(workspaceId, appId) {
    const alertStore = useAlertStore();

    const currentApp = ref({ name: "", sections: [] });
    const status = ref("loading");
    const savePending = ref(false);
    const fieldExpandRequest = reactive({});
    const nameFillErrors = reactive({});
    const availableTables = ref([]);
    const loadingTables = ref(false);
    const previewMembers = ref([]);
    const typeChangeConfirm = reactive({ show: false, sectionId: "", newType: "" });

    const savedPayload = ref("");
    const savedSectionIds = ref([]);

    const loadRequest = useLatestRequest();
    const tablesRequest = useLatestRequest();
    const membersRequest = useLatestRequest();

    const payloadOf = (app) => JSON.stringify(appPayload(app, workspaceId.value));

    const isDirty = computed(
        () => status.value === "ready" && payloadOf(currentApp.value) !== savedPayload.value,
    );

    async function load() {
        const request = loadRequest.start();

        if (appId.value === NEW_APP_ID) {
            currentApp.value = blankApp();
            savedPayload.value = payloadOf(currentApp.value);
            savedSectionIds.value = [];
            status.value = "ready";

            return;
        }

        status.value = "loading";
        try {
            const { data } = await appService.getWorkspaceApp(workspaceId.value, appId.value);

            if (!request.isCurrent()) return;

            currentApp.value = appFromApi(data);
            savedPayload.value = payloadOf(currentApp.value);
            savedSectionIds.value = (data.sections || []).map((s) => s.id);
            status.value = "ready";
        } catch (err) {
            if (!request.isCurrent()) return;

            const code = err?.response?.status;

            if (code === 403) {
                const submissionsOnly = await canReadSubmissions();

                if (!request.isCurrent()) return;

                status.value = submissionsOnly ? "submissions_only" : "forbidden";

                return;
            }

            if (code === 404) {
                status.value = "not_found";

                return;
            }

            status.value = "failed";
            alertStore.showError(extractErrorMessage(err));
        }
    }

    // Someone who edits apps reads an app's submissions even where their
    // roles do not open the app itself; they get only that tab.
    async function canReadSubmissions() {
        try {
            await appService.getAppSessions(workspaceId.value, appId.value, { limit: 1 });

            return true;
        } catch {
            return false;
        }
    }

    function updateApp(patch) {
        Object.assign(currentApp.value, patch);
    }

    // An image is stored as soon as it is picked, so it needs a saved app.
    async function setImage(kind, file) {
        const app = currentApp.value;

        try {
            const res = file
                ? await appService.setAppImage(workspaceId.value, app.id, kind, file)
                : await appService.removeAppImage(workspaceId.value, app.id, kind);

            Object.assign(app, {
                cover_image: res.data.cover_image || "",
                cover_position: res.data.cover_position,
                logo: res.data.logo || "",
            });
        } catch (err) {
            alertStore.showError(extractErrorMessage(err));
        }
    }

    async function saveApp() {
        const app = currentApp.value;

        if (status.value !== "ready" || savePending.value) return;
        for (const s of app.sections) {
            if (sectionLacksName(s)) {
                nameFillErrors[s.id] = true;
                fieldExpandRequest[s.id] = "name";
                nextTick(() => {
                    delete fieldExpandRequest[s.id];
                });
                alertStore.showError(
                    t.value("projects.app_builder.error.name_hidden", { section: s.tableName }),
                );

                return;
            }
        }

        savePending.value = true;
        try {
            const payload = appPayload(app, workspaceId.value);
            const sent = JSON.stringify(payload);

            if (!app.id) {
                const { data } = await appService.createWorkspaceApp(workspaceId.value, {
                    ...payload,
                    sections: [],
                });

                // Kept at once, so a retry after a failed update below
                // updates this app rather than creating another.
                app.id = data.id;
            }

            const res = await appService.updateWorkspaceApp(workspaceId.value, app.id, payload);

            savedSectionIds.value = (res.data?.sections || []).map((s) => s.id);

            if (currentApp.value === app) {
                if (payloadOf(app) === sent) {
                    currentApp.value = { ...app, ...appFromApi(res.data) };
                    savedPayload.value = payloadOf(currentApp.value);
                } else {
                    savedPayload.value = sent;
                }
            }

            alertStore.showSuccess(t.value("projects.app_builder.saved"));
        } catch (err) {
            alertStore.showError(extractErrorMessage(err));
        } finally {
            savePending.value = false;
        }
    }

    async function loadTables() {
        const request = tablesRequest.start();

        availableTables.value = [];
        if (!workspaceId.value) return;
        loadingTables.value = true;
        try {
            const res = await appService.getAllTablesForUser(workspaceId.value);

            if (!request.isCurrent()) return;

            availableTables.value = (res?.data || [])
                .filter((tbl) => tbl.id)
                .map((tbl) => ({
                    id: tbl.id,
                    name: tbl.name,
                    displayName: displayNameText(tbl.display_name) || tbl.name,
                    workspaceId: tbl.workspace_id,
                    workspaceName: tbl.workspace_name || "",
                    linked: !!tbl.linked,
                    singleSelect: !!tbl.single_select,
                    parentTableId: tbl.parent_table_id || "",
                    headers: (tbl.headers || []).filter(
                        (h) =>
                            ![
                                "id",
                                "created_at",
                                "updated_at",
                                "deleted_at",
                                "created_by",
                            ].includes(h.name),
                    ),
                    views: (tbl.options || [])
                        .filter((v) => v.id && v.name)
                        .map((v) => ({
                            id: v.id,
                            name: v.name,
                            viewType: v.view_type,
                            order: viewOrder(v.order),
                        })),
                }));
        } catch (err) {
            if (request.isCurrent()) alertStore.showError(extractErrorMessage(err));
        } finally {
            if (request.isCurrent()) loadingTables.value = false;
        }
    }

    function isSectionAdded(tableId) {
        return currentApp.value.sections.some((s) => s.tableId === tableId);
    }

    // A table's own rules decide what a new section starts as: a table that
    // names its rows needs no Name typed, and a lines table is a repeating
    // section. The section is there at once and takes them when they arrive.
    async function applyTableDefaults(section) {
        let saved;

        try {
            saved = (await appService.getTableRules(section.workspaceId, section.tableId)).data
                ?.rules;
        } catch {
            return;
        }

        const field = saved?.rules?.name_from?.field;

        if (field) {
            section.nameFillSectionId = section.id;
            section.nameFillField = field;

            const name = section.fields.find((f) => f.name === "name");

            if (name) name.required = false;
        }

        if (saved?.lines_of_table_id && section.sectionType === "form") {
            section.sectionType = "repeating";
        }
    }

    function addSection(table) {
        if (isSectionAdded(table.id)) return;
        const section = {
            id: crypto.randomUUID(),
            tableId: table.id,
            workspaceId: table.workspaceId || workspaceId.value,
            workspaceName: table.workspaceName || "",
            tableName: table.displayName || table.name,
            title: table.displayName || table.name,
            sectionType: "form",
            views: table.views || [],
            fields: table.headers.map((h) => ({
                headerId: h.id || h.name,
                name: h.name,
                label: displayNameText(h.display_name) || h.name,
                displayName: displayNameText(h.display_name),
                placeholder: "",
                required: h.name === "name",
                columnWidth: "full",
                visible: true,
                fieldType: h.header_usage || "text",
                linkedId: h.linked_id || "",
                parentTableId: h.parent_table_id || h.table_data?.parent_table_id || "",
                singleSelect: Boolean(h.single_select || h.single_link),
                formula: h.formula || null,
            })),
        };

        currentApp.value.sections.push(section);
        const added = currentApp.value.sections.at(-1);

        applyTableDefaults(added);
    }

    function findSection(sectionId) {
        return currentApp.value.sections.find((s) => s.id === sectionId);
    }

    function updateSection(sectionId, patch) {
        const section = findSection(sectionId);

        if (!section) return;
        Object.assign(section, patch);
    }

    function updateField(sectionId, fieldName, patch) {
        const field = findSection(sectionId)?.fields.find((f) => f.name === fieldName);

        if (field) Object.assign(field, patch);
        if (fieldName === "name" && patch.visible) delete nameFillErrors[sectionId];
    }

    function removeSection(sectionId) {
        const app = currentApp.value;

        if (findSection(sectionId)?.hasSubmissions) return;
        app.sections = app.sections.filter((s) => s.id !== sectionId);
    }

    function changeSectionType(sectionId, newType) {
        const section = findSection(sectionId);

        if (!section || section.hasSubmissions) return;
        const appHasSubmissions = currentApp.value.sections.some((s) => s.hasSubmissions);

        if (section.sectionType !== newType && appHasSubmissions) {
            typeChangeConfirm.show = true;
            typeChangeConfirm.sectionId = sectionId;
            typeChangeConfirm.newType = newType;

            return;
        }

        section.sectionType = newType;
    }

    function confirmTypeChange() {
        const section = findSection(typeChangeConfirm.sectionId);

        if (section) section.sectionType = typeChangeConfirm.newType;
        typeChangeConfirm.show = false;
    }

    function cancelTypeChange() {
        typeChangeConfirm.show = false;
    }

    function applyView(sectionId, viewOrder) {
        const section = findSection(sectionId);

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
        const app = currentApp.value;
        const idx = app.sections.findIndex((s) => s.id === sectionId);
        const target = idx + direction;

        if (target < 0 || target >= app.sections.length) return;
        const sections = [...app.sections];

        [sections[idx], sections[target]] = [sections[target], sections[idx]];
        app.sections = sections;
    }

    function reorderSections(sections) {
        currentApp.value.sections = sections;
    }

    async function loadPreviewMembers() {
        const request = membersRequest.start();

        previewMembers.value = [];
        if (!workspaceId.value) return;
        try {
            const res = await workspaceService.searchWorkspaceMembers(
                workspaceId.value,
                "",
                100,
                0,
            );

            if (!request.isCurrent()) return;

            previewMembers.value = (res?.data || []).filter((m) => m?.id);
        } catch (err) {
            if (request.isCurrent()) alertStore.showError(extractErrorMessage(err));
        }
    }

    watch(
        workspaceId,
        () => {
            loadTables();
            loadPreviewMembers();
        },
        { immediate: true },
    );

    watch(
        appId,
        (id) => {
            if (id) load();
        },
        { immediate: true },
    );

    return {
        currentApp,
        status,
        savePending,
        isDirty,
        savedSectionIds,
        fieldExpandRequest,
        nameFillErrors,
        availableTables,
        loadingTables,
        previewMembers,
        typeChangeConfirm,
        load,
        updateApp,
        setImage,
        saveApp,
        addSection,
        updateSection,
        updateField,
        removeSection,
        changeSectionType,
        confirmTypeChange,
        cancelTypeChange,
        applyView,
        moveSection,
        reorderSections,
    };
}
