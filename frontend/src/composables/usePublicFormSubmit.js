// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

import { ref } from "vue";
import { t } from "@/i18n/index.js";
import formService from "@/services/formService";
import { extractErrorMessage } from "@/utils/errors";
import { isFieldVisible, resolveFieldType } from "@/utils/projects/forms";

export function usePublicFormSubmit() {
    const submitting = ref(false);
    const submitError = ref(null);
    const fieldErrors = ref({});
    // Honeypot: see PublicForm.vue's hidden field for how this gets filled.
    const honeypot = ref("");

    function fieldType(field) {
        return resolveFieldType(field.field_type, field.linked_id);
    }

    // Returns the created task on success (or `true` if the backend response
    // carries no body), null on validation or submit failure. visibleFields,
    // values and fileSelections are the plain (unwrapped) current state from
    // the caller. submittedBy is the workspace member testing the form via
    // FormView's preview tab; public submitters pass none.
    async function submitForm(token, visibleFields, values, fileSelections, submittedBy = "") {
        submitError.value = null;
        fieldErrors.value = {};

        // Validate required fields. Collect per-field errors.
        for (const field of visibleFields) {
            const val = values[field.header_name];
            const empty =
                val === undefined ||
                val === null ||
                val === "" ||
                (Array.isArray(val) && val.length === 0);

            if (field.required && empty && isFieldVisible(field, values)) {
                fieldErrors.value[field.header_name] = t.value("common.error.required_field");
            }
        }

        if (Object.keys(fieldErrors.value).length > 0) return null;

        // Build WorkspaceHeaders-shaped array: name = column name, value = chosen value
        const fields = visibleFields.map((f) => {
            let val = values[f.header_name];

            // Linked field returns an object {id, name}. Send the id string.
            if (val && typeof val === "object" && !Array.isArray(val)) {
                val = val.id || val.name || "";
            }

            // Multi-select returns array. Join as comma string for now.
            if (Array.isArray(val)) {
                val = val.map((v) => (v && typeof v === "object" ? v.id || v.name : v)).join(",");
            }

            return {
                id: f.header_id,
                name: f.header_name,
                value: val ?? "",
            };
        });

        submitting.value = true;
        try {
            // Upload files for file fields first
            for (const f of visibleFields) {
                if (fieldType(f) !== "file") continue;
                const files = fileSelections[f.header_name];

                if (!files?.length) continue;
                const res = await formService.uploadPublicFormFiles(token, files);
                const meta = res.data; // []{ id, name, size, type }
                const fieldEntry = fields.find((x) => x.name === f.header_name);

                if (fieldEntry) {
                    fieldEntry.value = meta.map((m) => m.id).join(",");
                }
            }

            const response = await formService.submitPublicForm(
                token,
                fields,
                submittedBy,
                honeypot.value,
            );

            return response.data ?? true;
        } catch (e) {
            submitError.value = extractErrorMessage(e);

            return null;
        } finally {
            submitting.value = false;
        }
    }

    return { submitting, submitError, fieldErrors, fieldType, honeypot, submitForm };
}
