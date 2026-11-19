// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

import { computed, ref, watch } from "vue";
import { t } from "@/i18n/index.js";
import appService from "@/services/appService";
import { useAlertStore } from "@/store/alerts";
import { extractErrorMessage } from "@/utils/errors";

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
        permLevel: s.perm_level || 0,
        tableId: s.table_id,
        workspaceId: s.workspace_id || "",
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
            // Repeating-table column width in px, unrelated to columnWidth's
            // full/left/right position.
            columnWidthPx: f.column_width || 0,
            visibilityRule: visibilityRuleFromApi(f.visibility_rule),
        })),
    };
}

function appFromApi(a) {
    return {
        ...a,
        sections: (a.sections || []).map(mapSectionFromApi),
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

    const savedPayload = ref("");

    let loadRequest = 0;

    const payloadOf = (app) => JSON.stringify(appPayload(app, workspaceId.value));

    const isDirty = computed(
        () => status.value === "ready" && payloadOf(currentApp.value) !== savedPayload.value,
    );

    async function load() {
        const request = ++loadRequest;

        if (appId.value === NEW_APP_ID) {
            currentApp.value = blankApp();
            savedPayload.value = payloadOf(currentApp.value);
            status.value = "ready";

            return;
        }

        status.value = "loading";
        try {
            const { data } = await appService.getWorkspaceApp(workspaceId.value, appId.value);

            if (request !== loadRequest) return;

            currentApp.value = appFromApi(data);
            savedPayload.value = payloadOf(currentApp.value);
            status.value = "ready";
        } catch (err) {
            if (request !== loadRequest) return;

            const code = err?.response?.status;

            if (code === 403) {
                status.value = "forbidden";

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

    function updateApp(patch) {
        Object.assign(currentApp.value, patch);
    }

    async function saveApp() {
        const app = currentApp.value;

        if (status.value !== "ready" || savePending.value) return;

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
        load,
        updateApp,
        saveApp,
    };
}
