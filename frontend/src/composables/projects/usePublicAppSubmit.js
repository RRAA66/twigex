// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

import { reactive, ref } from "vue";
import { t } from "@/i18n/index.js";
import appService from "@/services/appService";
import { useAlertStore } from "@/store/alerts";
import { extractErrorMessage } from "@/utils/errors";
import {
    isFieldVisible,
    normalizeFieldValue,
    resolveSectionFieldType,
    SYSTEM_FIELDS,
} from "@/utils/projects/appSectionSync";

// Owns the live row data, errors and in-flight state for App Builder's
// public submission flow — extracted from PublicApp.vue, mirroring
// usePublicFormSubmit.js's role for the (simpler, single-table) form flow.
export function usePublicAppSubmit() {
    const alertStore = useAlertStore();

    const formData = reactive({});
    const fieldErrors = reactive({});
    const fileSelections = reactive({});
    const selectedLinks = reactive({});
    const isSubmitting = ref(false);
    const submitted = ref(false);
    // Honeypot: a field real users never see or fill in. Bound to an input
    // that's visually hidden but still in the DOM, so simple bots that
    // auto-fill every field get caught. A non-empty value here means the
    // submission is dropped silently on the backend (fake success, no error),
    // so the bot has no signal it was caught.
    const honeypot = ref("");

    function makeEmptyRow(section) {
        const row = {};

        for (const field of section.fields || []) {
            row[field.header_name] = "";
        }

        return row;
    }

    function initFormData(sections) {
        for (const section of sections || []) {
            formData[section.id] = [makeEmptyRow(section)];
        }
    }

    function resetForm(sections) {
        submitted.value = false;
        honeypot.value = "";
        Object.keys(fieldErrors).forEach((k) => delete fieldErrors[k]);
        Object.keys(fileSelections).forEach((k) => delete fileSelections[k]);
        Object.keys(selectedLinks).forEach((k) => delete selectedLinks[k]);
        initFormData(sections);
    }

    function addRow(sectionId, section) {
        formData[sectionId] = [...(formData[sectionId] || []), makeEmptyRow(section)];
    }

    function removeRow(sectionId, rowIdx) {
        formData[sectionId] = (formData[sectionId] || []).filter((_, i) => i !== rowIdx);
    }

    function handleFileChange(sectionId, rowIdx, field, files) {
        const key = `${sectionId}.${rowIdx}.${field.header_name}`;

        fileSelections[key] = files || [];
    }

    function toggleLink(sectionId, recordId) {
        if (!selectedLinks[sectionId]) selectedLinks[sectionId] = new Set();
        if (selectedLinks[sectionId].has(recordId)) {
            selectedLinks[sectionId].delete(recordId);
        } else {
            selectedLinks[sectionId].add(recordId);
        }
    }

    function isLinked(sectionId, recordId) {
        return selectedLinks[sectionId]?.has(recordId) ?? false;
    }

    function normalizeRow(row) {
        const fields = {};

        for (const [k, v] of Object.entries(row)) {
            fields[k] = normalizeFieldValue(v);
        }

        return fields;
    }

    // visibleSections: sections with at least one visible field, filtered by
    // the caller the same way it's filtered for rendering. Returns true on
    // success, false on validation failure or a submit error (already shown
    // to the user via alertStore).
    async function submitApp(token, visibleSections) {
        Object.keys(fieldErrors).forEach((k) => delete fieldErrors[k]);

        for (const section of visibleSections) {
            if (section.section_type === "list") continue;
            const rows = formData[section.id] || [];

            for (const [rowIdx, row] of rows.entries()) {
                for (const field of section.fields.filter(
                    (f) =>
                        f.visible &&
                        f.required &&
                        !SYSTEM_FIELDS.includes(f.header_name) &&
                        isFieldVisible(f, row),
                )) {
                    const val = row[field.header_name];
                    const empty =
                        val === undefined ||
                        val === null ||
                        val === "" ||
                        (Array.isArray(val) && val.length === 0);

                    if (empty) {
                        fieldErrors[`${section.id}.${rowIdx}.${field.header_name}`] = t.value(
                            "common.error.required_field",
                        );
                    }
                }
            }
        }

        if (Object.keys(fieldErrors).length > 0) return false;

        isSubmitting.value = true;
        try {
            for (const section of visibleSections) {
                if (section.section_type === "list") continue;
                const rows = formData[section.id] || [];

                for (const [rowIdx, row] of rows.entries()) {
                    for (const field of section.fields.filter(
                        (f) => f.visible && resolveSectionFieldType(f) === "file",
                    )) {
                        const key = `${section.id}.${rowIdx}.${field.header_name}`;
                        const files = fileSelections[key];

                        if (!files?.length) continue;
                        const res = await appService.uploadPublicAppFiles(token, files);

                        row[field.header_name] = (res.data || []).map((m) => m.id).join(",");
                    }
                }
            }

            const sections = visibleSections.flatMap((s) => {
                if (s.section_type === "list") {
                    const selected = selectedLinks[s.id] ? [...selectedLinks[s.id]] : [];

                    if (!selected.length) return [];

                    return [
                        {
                            section_id: s.id,
                            table_id: s.table_id,
                            workspace_id: s.workspace_id || "",
                            fields: {},
                            linked_items: selected,
                        },
                    ];
                }

                return (formData[s.id] || []).map((row) => ({
                    section_id: s.id,
                    table_id: s.table_id,
                    workspace_id: s.workspace_id || "",
                    fields: normalizeRow(row),
                }));
            });

            await appService.submitPublicApp(token, { sections, honeypot: honeypot.value });
            submitted.value = true;

            return true;
        } catch (err) {
            alertStore.showError(extractErrorMessage(err));

            return false;
        } finally {
            isSubmitting.value = false;
        }
    }

    return {
        formData,
        fieldErrors,
        fileSelections,
        selectedLinks,
        isSubmitting,
        submitted,
        honeypot,
        initFormData,
        resetForm,
        addRow,
        removeRow,
        handleFileChange,
        toggleLink,
        isLinked,
        submitApp,
    };
}
