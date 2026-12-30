// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

import { nextTick, reactive, ref, toValue, watch } from "vue";
import { t } from "@/i18n/index.js";
import appService from "@/services/appService";
import { extractErrorMessage } from "@/utils/errors";
import { safeHref } from "@/utils/links";
import {
    appFieldType,
    applyLinkedFieldChange,
    isFieldVisible,
    normalizeFieldValue,
    recomputeSectionCalcFields,
    rowFields,
    SYSTEM_FIELDS,
    syncCrossSectionAggregation,
    syncLineRollups,
    syncNameFill,
} from "@/utils/projects/appSectionSync";

// sections is every section of the app, so totals and name fills also reach
// sections the page does not draw.
export function usePublicAppSubmit(sections) {
    const formData = reactive({});
    const fieldErrors = reactive({});
    const selectedLinks = reactive({});
    const isSubmitting = ref(false);
    const submitted = ref(false);
    const submitError = ref("");
    // A bot fills every input; the server then drops the submission while
    // answering as if it was saved.
    const honeypot = ref("");
    // The keys of fieldErrors that hold a link the server would refuse; those
    // stay until the link is safe, not merely filled.
    const unsafeLinks = new Set();

    // A date that defaults to today starts as the day where the user is.
    function todayText() {
        const d = new Date();

        return [
            d.getFullYear(),
            String(d.getMonth() + 1).padStart(2, "0"),
            String(d.getDate()).padStart(2, "0"),
        ].join("-");
    }

    function makeEmptyRow(section) {
        const row = {};

        for (const field of section.fields || []) {
            row[field.header_name] = field.default_value === "today" ? todayText() : "";
        }

        return row;
    }

    function initFormData(list) {
        for (const section of list || []) {
            formData[section.id] = [makeEmptyRow(section)];
        }
    }

    function ensureRows(list) {
        initFormData((list || []).filter((section) => !(section.id in formData)));
    }

    function resetForm(list) {
        submitted.value = false;
        submitError.value = "";
        honeypot.value = "";
        Object.keys(fieldErrors).forEach((k) => delete fieldErrors[k]);
        Object.keys(selectedLinks).forEach((k) => delete selectedLinks[k]);
        initFormData(list);
    }

    function addRow(sectionId, section) {
        formData[sectionId] = [...(formData[sectionId] || []), makeEmptyRow(section)];
    }

    function removeRow(sectionId, rowIdx) {
        formData[sectionId] = (formData[sectionId] || []).filter((_, i) => i !== rowIdx);
    }

    // A picked record also fills the fields set to fetch from it.
    function setField(section, rowIdx, field, value) {
        const type = appFieldType(field);

        if (type === "single-select" || type === "link") {
            applyLinkedFieldChange(formData, section, rowIdx, field, value);
        } else {
            formData[section.id][rowIdx][field.header_name] = value;
        }
    }

    function toggleLink(sectionId, recordId) {
        if (!selectedLinks[sectionId]) selectedLinks[sectionId] = new Set();
        if (selectedLinks[sectionId].has(recordId)) {
            selectedLinks[sectionId].delete(recordId);
        } else {
            selectedLinks[sectionId].add(recordId);
        }
    }

    function isEmpty(val) {
        return (
            val === undefined ||
            val === null ||
            (typeof val === "string" && val.trim() === "") ||
            (Array.isArray(val) && val.length === 0)
        );
    }

    // A row nothing was typed in: a field left at its starting value, an
    // unticked box and what a calculation or a total gave do not count.
    function isUntouched(section, row) {
        const start = makeEmptyRow(section);
        const totals = (section.aggregation_rules || []).map((r) => r.target_field);

        return section.fields
            .filter(
                (f) =>
                    f.visible &&
                    !f.read_only &&
                    appFieldType(f) !== "calculated" &&
                    !totals.includes(f.header_name),
            )
            .every((f) => {
                const val = row[f.header_name];

                return isEmpty(val) || val === false || val === start[f.header_name];
            });
    }

    function isBlankLine(section, row) {
        return section.section_type === "repeating" && isUntouched(section, row);
    }

    function nothingTyped(visibleSections) {
        return visibleSections.every((s) =>
            s.section_type === "list"
                ? !selectedLinks[s.id]?.size
                : (formData[s.id] || []).every((row) => isUntouched(s, row)),
        );
    }

    function isUnsafeLink(val) {
        return !isEmpty(val) && safeHref(val) === null;
    }

    const hiddenBefore = new WeakMap();

    // A field is cleared when its rule hides it, so its answer does not come
    // back when it shows again. Only a field just hidden is: what the page
    // works out keeps being written to hidden fields, which would never settle.
    function clearNewlyHidden(section) {
        const start = makeEmptyRow(section);

        for (const row of formData[section.id] || []) {
            const before = hiddenBefore.get(row) || new Set();
            const hidden = new Set(
                (section.fields || [])
                    .filter((f) => !isFieldVisible(f, row, section.fields))
                    .map((f) => f.header_name),
            );

            for (const name of hidden) {
                if (!before.has(name)) row[name] = start[name];
            }

            hiddenBefore.set(row, hidden);
        }
    }

    function clearFilledErrors() {
        for (const key of Object.keys(fieldErrors)) {
            const [sectionId, rowIdx, name] = key.split(".");
            const val = formData[sectionId]?.[rowIdx]?.[name];

            if (isEmpty(val) || (unsafeLinks.has(key) && isUnsafeLink(val))) continue;
            delete fieldErrors[key];
            unsafeLinks.delete(key);
        }
    }

    // Only the answers the row shows are sent: the server drops the rest.
    function normalizeRow(section, row) {
        const fields = {};

        // A field the role may only read is shown, never sent.
        for (const field of rowFields(section, row).filter((f) => !f.read_only)) {
            fields[field.header_name] = normalizeFieldValue(row[field.header_name]);
        }

        return fields;
    }

    function validate(visibleSections) {
        Object.keys(fieldErrors).forEach((k) => delete fieldErrors[k]);
        unsafeLinks.clear();

        for (const section of visibleSections) {
            if (section.section_type === "list") continue;
            const rows = formData[section.id] || [];

            for (const [rowIdx, row] of rows.entries()) {
                if (isBlankLine(section, row)) continue;

                for (const field of section.fields.filter(
                    (f) =>
                        f.visible &&
                        f.required &&
                        !f.read_only &&
                        !SYSTEM_FIELDS.includes(f.header_name) &&
                        isFieldVisible(f, row, section.fields),
                )) {
                    if (isEmpty(row[field.header_name])) {
                        fieldErrors[`${section.id}.${rowIdx}.${field.header_name}`] = t.value(
                            "common.error.required_field",
                        );
                    }
                }

                // Every row gets a Name: the table's rule gives it, or the
                // submitter does. The server refuses a row without one.
                if (
                    !section.name_fill_field &&
                    section.fields.some(
                        (f) => f.header_name === "name" && f.visible && !f.read_only,
                    ) &&
                    isEmpty(row.name) &&
                    !fieldErrors[`${section.id}.${rowIdx}.name`]
                ) {
                    fieldErrors[`${section.id}.${rowIdx}.name`] = t.value(
                        "common.error.name_required",
                    );
                }

                // The server refuses these too; saying so at the field shows
                // which answer to change.
                for (const field of section.fields.filter(
                    (f) =>
                        f.visible &&
                        appFieldType(f) === "url" &&
                        isFieldVisible(f, row, section.fields),
                )) {
                    if (isUnsafeLink(row[field.header_name])) {
                        const key = `${section.id}.${rowIdx}.${field.header_name}`;

                        fieldErrors[key] = t.value("projects.app_builder.unsafe_link");
                        unsafeLinks.add(key);
                    }
                }
            }
        }

        return Object.keys(fieldErrors).length === 0;
    }

    function payloadSections(visibleSections) {
        return visibleSections.flatMap((s) => {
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

            return (formData[s.id] || [])
                .filter((row) => !isBlankLine(s, row))
                .map((row) => ({
                    section_id: s.id,
                    table_id: s.table_id,
                    workspace_id: s.workspace_id || "",
                    fields: normalizeRow(s, row),
                }));
        });
    }

    // visibleSections are the sections the page draws. preview checks the
    // answers and shows the thank-you screen without sending anything.
    async function submitApp(token, visibleSections, { preview = false } = {}) {
        if (isSubmitting.value) return false;

        isSubmitting.value = true;
        try {
            // An answer typed just before Submit is worked out first, so its
            // totals are checked and the message below is not cleared by it.
            await nextTick();
            submitError.value = "";
            if (!validate(visibleSections)) {
                submitError.value = t.value("projects.app_builder.public.check_fields");

                return false;
            }

            if (nothingTyped(visibleSections)) {
                submitError.value = t.value("projects.app_builder.public.nothing_filled");

                return false;
            }

            if (preview) {
                submitted.value = true;

                return true;
            }

            await appService.submitPublicApp(token, {
                sections: payloadSections(visibleSections),
                honeypot: honeypot.value,
            });
            submitted.value = true;

            return true;
        } catch (err) {
            submitError.value = extractErrorMessage(err);

            return false;
        } finally {
            isSubmitting.value = false;
        }
    }

    watch(
        formData,
        () => {
            const all = toValue(sections) || [];

            for (const section of all) {
                if (section.section_type !== "form" && section.section_type !== "repeating") {
                    continue;
                }

                clearNewlyHidden(section);
                recomputeSectionCalcFields(formData, section.id, section);
            }

            const isLine = (section, row) => !isBlankLine(section, row);

            for (const section of syncLineRollups(formData, all, isLine)) {
                recomputeSectionCalcFields(formData, section.id, section);
            }

            syncCrossSectionAggregation(formData, all, isLine);
            syncNameFill(formData, all);
            clearFilledErrors();
            submitError.value = "";
        },
        { deep: true },
    );

    return {
        formData,
        fieldErrors,
        selectedLinks,
        isSubmitting,
        submitted,
        submitError,
        honeypot,
        initFormData,
        ensureRows,
        resetForm,
        addRow,
        removeRow,
        setField,
        toggleLink,
        submitApp,
    };
}
