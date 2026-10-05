<!--
Copyright (c) 2022 Twigex, SIA.
SPDX-License-Identifier: AGPL-3.0-only
-->
<template>
    <div class="public-form-page">
        <div v-if="loading" class="loading">{{ t("projects.form_view.loading") }}</div>

        <div v-else-if="error" class="error-state">
            <p>{{ error }}</p>
        </div>

        <div v-else-if="submitted" class="success-state">
            <div class="success-icon">✓</div>
            <h2>{{ t("projects.form_view.success.title") }}</h2>
            <p>{{ t("projects.form_view.success.body") }}</p>
        </div>

        <div v-else-if="form" class="public-form" :style="accentStyle">
            <div class="form-header">
                <div v-if="form.cover_image" class="form-header-cover">
                    <img
                        :src="`/api/workspaces/file/${form.cover_image}`"
                        alt="cover"
                        :style="{ objectPosition: `50% ${form.cover_position ?? 50}%` }"
                    />
                </div>
                <div class="form-header-body">
                    <img
                        v-if="form.logo"
                        :src="`/api/workspaces/file/${form.logo}`"
                        class="form-logo"
                        alt="logo"
                    />
                    <h1 class="form-title">
                        {{ form.title || form.name || t("projects.form_view.untitled_form") }}
                    </h1>
                    <p v-if="form.description" class="form-desc">{{ form.description }}</p>
                </div>
            </div>

            <div class="form-fields-wrap">
                <div class="form-fields-grid">
                    <div
                        v-for="(field, index) in visibleFields"
                        :key="index"
                        class="form-field"
                        :class="
                            field.column_position === 'left' || field.column_position === 'right'
                                ? ''
                                : 'form-col-full'
                        "
                    >
                        <label class="field-label">
                            {{ field.label || field.header_id }}
                            <span v-if="field.required" class="required-star">*</span>
                        </label>
                        <p v-if="field.description" class="field-desc">{{ field.description }}</p>

                        <!-- checkbox / bool -->
                        <div v-if="fieldType(field) === 'checkbox'" class="field-input-wrap">
                            <label class="checkbox-label">
                                <input
                                    type="checkbox"
                                    v-model="values[field.header_name]"
                                    class="field-checkbox"
                                />
                                <span>{{
                                    field.placeholder || t("projects.form_view.placeholder.yes")
                                }}</span>
                            </label>
                        </div>

                        <!-- date -->
                        <div v-else-if="fieldType(field) === 'date'" class="field-input-wrap">
                            <FormDatePicker
                                :modelValue="values[field.header_name]"
                                :placeholder="
                                    field.placeholder ||
                                    t('projects.form_view.placeholder.pick_date')
                                "
                                confirmLabel="Add"
                                @update:modelValue="values[field.header_name] = $event"
                            />
                        </div>

                        <!-- number -->
                        <div v-else-if="fieldType(field) === 'number'" class="field-input-wrap">
                            <input
                                type="number"
                                v-model="values[field.header_name]"
                                class="field-input"
                                :placeholder="
                                    field.placeholder || t('projects.form_view.placeholder.number')
                                "
                            />
                        </div>

                        <!-- decimal -->
                        <div v-else-if="fieldType(field) === 'decimal'" class="field-input-wrap">
                            <input
                                type="number"
                                step="0.01"
                                v-model="values[field.header_name]"
                                class="field-input"
                                :placeholder="
                                    field.placeholder || t('projects.form_view.placeholder.decimal')
                                "
                            />
                        </div>

                        <!-- url -->
                        <div v-else-if="fieldType(field) === 'url'" class="field-input-wrap">
                            <input
                                type="url"
                                v-model="values[field.header_name]"
                                class="field-input"
                                :placeholder="
                                    field.placeholder || t('projects.form_view.placeholder.url')
                                "
                            />
                        </div>

                        <!-- assignee / member picker -->
                        <div v-else-if="fieldType(field) === 'assignee'" class="field-input-wrap">
                            <FormMemberPicker
                                workspaceId=""
                                :members="formMembers"
                                :modelValue="values[field.header_name] || ''"
                                :placeholder="
                                    field.placeholder ||
                                    t('projects.form_view.placeholder.select_person')
                                "
                                @update:modelValue="values[field.header_name] = $event"
                            />
                        </div>

                        <!-- single-select linked -->
                        <div
                            v-else-if="fieldType(field) === 'single-select'"
                            class="field-input-wrap"
                        >
                            <PublicLinkedPicker
                                :token="route.params.token"
                                :linkedId="field.linked_id"
                                :singleSelect="true"
                                :modelValue="values[field.header_name]"
                                @update:modelValue="values[field.header_name] = $event"
                            />
                        </div>

                        <!-- multi-select linked -->
                        <div
                            v-else-if="fieldType(field) === 'multi-select'"
                            class="field-input-wrap"
                        >
                            <PublicLinkedPicker
                                :token="route.params.token"
                                :linkedId="field.parent_table_id || field.linked_id"
                                :singleSelect="false"
                                :modelValue="values[field.header_name]"
                                @update:modelValue="values[field.header_name] = $event"
                            />
                        </div>

                        <!-- master link: pick a workspace table -->
                        <div
                            v-else-if="fieldType(field) === 'master-link'"
                            class="field-input-wrap"
                            style="position: relative"
                        >
                            <div
                                class="ml-display"
                                @click="
                                    masterLinkOpen[field.header_name] =
                                        !masterLinkOpen[field.header_name]
                                "
                            >
                                <span v-if="values[field.header_name]" class="ml-tag">
                                    {{
                                        (form.link_tables || []).find(
                                            (t) => t.id === values[field.header_name],
                                        )?.display_name ||
                                        (form.link_tables || []).find(
                                            (t) => t.id === values[field.header_name],
                                        )?.name ||
                                        values[field.header_name]
                                    }}
                                </span>
                                <span v-else class="ml-placeholder">{{
                                    field.placeholder ||
                                    t("projects.form_view.placeholder.select_table")
                                }}</span>
                                <svg
                                    class="ml-chevron"
                                    xmlns="http://www.w3.org/2000/svg"
                                    fill="none"
                                    viewBox="0 0 24 24"
                                    stroke-width="1.5"
                                    stroke="currentColor"
                                >
                                    <path
                                        stroke-linecap="round"
                                        stroke-linejoin="round"
                                        d="m19.5 8.25-7.5 7.5-7.5-7.5"
                                    />
                                </svg>
                            </div>
                            <div v-if="masterLinkOpen[field.header_name]" class="ml-dropdown">
                                <div
                                    v-for="tbl in form.link_tables || []"
                                    :key="tbl.id"
                                    class="ml-option"
                                    :class="{
                                        'ml-option--selected': values[field.header_name] === tbl.id,
                                    }"
                                    @click="
                                        values[field.header_name] = tbl.id;
                                        masterLinkOpen[field.header_name] = false;
                                    "
                                >
                                    {{ tbl.display_name || tbl.name }}
                                    <span
                                        v-if="values[field.header_name] === tbl.id"
                                        class="ml-check"
                                        >✓</span
                                    >
                                </div>
                                <div v-if="!(form.link_tables || []).length" class="ml-empty">
                                    {{ t("projects.form_view.no_tables_available") }}
                                </div>
                            </div>
                        </div>

                        <!-- file upload -->
                        <div v-else-if="fieldType(field) === 'file'" class="field-input-wrap">
                            <div class="file-upload-area">
                                <label class="file-upload-label">
                                    <input
                                        type="file"
                                        multiple
                                        class="file-upload-input"
                                        @change="handleFileChange(field, $event)"
                                    />
                                    <span class="file-upload-btn">{{
                                        t("projects.form_view.action.choose_files")
                                    }}</span>
                                </label>
                                <div
                                    v-if="fileSelections[field.header_name]?.length"
                                    class="file-list"
                                >
                                    <span
                                        v-for="(f, i) in fileSelections[field.header_name]"
                                        :key="i"
                                        class="file-tag"
                                        >{{ f.name }}</span
                                    >
                                </div>
                            </div>
                        </div>

                        <!-- text / default -->
                        <div v-else class="field-input-wrap">
                            <input
                                type="text"
                                v-model="values[field.header_name]"
                                class="field-input"
                                :placeholder="
                                    field.placeholder ||
                                    t('projects.form_view.placeholder.your_answer')
                                "
                            />
                        </div>

                        <p v-if="fieldErrors[field.header_name]" class="field-error">
                            {{ fieldErrors[field.header_name] }}
                        </p>
                    </div>
                </div>
                <!-- /form-fields-grid -->

                <div v-if="submitError" class="submit-error">{{ submitError }}</div>

                <button class="btn-submit" @click="submitForm" :disabled="submitting">
                    {{
                        submitting
                            ? t("projects.form_view.action.submitting")
                            : t("projects.form_view.action.submit")
                    }}
                </button>
            </div>
        </div>
    </div>
</template>

<script setup>
import { ref, computed, onMounted } from "vue";
import { useRoute, useRouter } from "vue-router";
import { getUserIDFromCookie } from "@/utils/utils";
import formService from "@/services/formService";
import { extractErrorMessage } from "@/utils/errors";
import { t } from "@/i18n/index.js";
import PublicLinkedPicker from "@/components/Projects/PublicLinkedPicker.vue";
import FormMemberPicker from "@/components/Projects/FormMemberPicker.vue";
import FormDatePicker from "@/components/Projects/FormDatePicker.vue";

const route = useRoute();
const router = useRouter();

const loading = ref(true);
const error = ref(null);
const form = ref(null);
const values = ref({});
const submitting = ref(false);
const submitted = ref(false);
const submitError = ref(null);
const formMembers = ref([]);
const fileSelections = ref({}); // header_name -> File[]
const masterLinkOpen = ref({}); // header_name -> bool
const fieldErrors = ref({}); // header_name -> error string

function handleFileChange(field, event) {
    fileSelections.value[field.header_name] = Array.from(event.target.files || []);
}

const accentStyle = computed(() => ({
    "--accent": form.value?.accent_color || "#4f46e5",
}));

const visibleFields = computed(() => (form.value?.fields || []).filter((f) => f.visible !== false));

function fieldType(field) {
    const ft = field.field_type || "";
    if (ft === "default_date" || ft === "date") return "date";
    if (ft === "assignee" || ft === "default_assignee") return "assignee";
    if (ft === "url") return "url";
    if (ft === "bool" || ft === "checkbox") return "checkbox";
    if (ft === "number") return "number";
    if (ft === "decimal") return "decimal";
    if (ft === "single select" || ft === "status") {
        if (field.linked_id) return "single-select";
    }
    if (ft === "master link") return "master-link";
    if (ft === "link") return "multi-select";
    if (ft === "file") return "file";
    return "text";
}

onMounted(async () => {
    try {
        const res = await formService.getPublicForm(route.params.token);
        const data = res.data;
        if (data.requires_login && !getUserIDFromCookie()) {
            router.replace({ name: "login", query: { redirect: route.fullPath } });
            return;
        }
        form.value = data;
        formMembers.value = data.members || [];
        if (!data.active) {
            error.value = t.value("projects.form_view.form_inactive");
        }
    } catch {
        error.value = t.value("projects.form_view.form_not_found");
    } finally {
        loading.value = false;
    }
});

async function submitForm() {
    submitError.value = null;
    fieldErrors.value = {};

    // Validate required fields. Collect per-field errors.
    for (const field of visibleFields.value) {
        const val = values.value[field.header_name];
        const empty =
            val === undefined ||
            val === null ||
            val === "" ||
            (Array.isArray(val) && val.length === 0);
        if (field.required && empty) {
            fieldErrors.value[field.header_name] = t.value("common.error.required_field");
        }
    }
    if (Object.keys(fieldErrors.value).length > 0) return;

    // Build WorkspaceHeaders-shaped array: name = column name, value = chosen value
    const fields = visibleFields.value.map((f) => {
        let val = values.value[f.header_name];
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
        for (const f of visibleFields.value) {
            if (fieldType(f) !== "file") continue;
            const files = fileSelections.value[f.header_name];
            if (!files?.length) continue;
            const res = await formService.uploadPublicFormFiles(route.params.token, files);
            const meta = res.data; // []{ id, name, size, type }
            const fieldEntry = fields.find((x) => x.name === f.header_name);
            if (fieldEntry) {
                fieldEntry.value = meta.map((m) => m.id).join(",");
            }
        }

        await formService.submitPublicForm(route.params.token, fields, "");
        submitted.value = true;
    } catch (e) {
        submitError.value = extractErrorMessage(e);
    } finally {
        submitting.value = false;
    }
}
</script>

<style scoped>
.public-form-page {
    height: 100vh;
    overflow-y: auto;
    background: #f5f5f7;
    display: flex;
    align-items: flex-start;
    justify-content: center;
    padding: 48px 16px;
    box-sizing: border-box;
}

.loading,
.error-state {
    color: #6b7280;
    font-size: 1rem;
    margin-top: 80px;
}

.success-state {
    text-align: center;
    margin-top: 80px;
}

.success-icon {
    width: 64px;
    height: 64px;
    background: #d1fae5;
    color: #065f46;
    border-radius: 50%;
    display: flex;
    align-items: center;
    justify-content: center;
    font-size: 2rem;
    margin: 0 auto 16px;
}

.success-state h2 {
    font-size: 1.5rem;
    font-weight: 700;
    margin: 0 0 8px;
    color: #111;
}

.success-state p {
    color: #6b7280;
}

.public-form {
    width: 100%;
    max-width: 640px;
    background: #fff;
    border-radius: 10px;
    border-top: 4px solid var(--accent, #4f46e5);
    padding: 0;
    box-shadow: 0 4px 24px rgba(0, 0, 0, 0.08);
    position: relative;
}

.form-header {
    margin-bottom: 0;
}

.form-header-cover {
    width: 100%;
    height: 160px;
    overflow: hidden;
}

.form-header-cover img {
    width: 100%;
    height: 100%;
    object-fit: cover;
    display: block;
}

.form-header-body {
    padding: 40px 40px 32px;
}

.form-fields-wrap {
    padding: 0 40px 40px;
}

.form-fields-grid {
    display: grid;
    grid-template-columns: 1fr 1fr;
    gap: 12px;
}

.form-col-full {
    grid-column: span 2;
}

.form-logo {
    width: 56px;
    height: 56px;
    object-fit: contain;
    border-radius: 6px;
    border: 1px solid #e5e7eb;
    background: #f9fafb;
    margin-bottom: 16px;
    display: block;
}

.form-title {
    font-size: 1.75rem;
    font-weight: 700;
    color: #111;
    margin: 0 0 8px;
}

.form-desc {
    font-size: 0.9rem;
    color: #6b7280;
    margin: 0;
}

.form-field {
    margin-bottom: 0;
}

.field-label {
    display: block;
    font-size: 0.75rem;
    font-weight: 500;
    color: #4b5563;
    margin-bottom: 4px;
}

.required-star {
    color: #ef4444;
    margin-left: 2px;
}

.field-desc {
    font-size: 0.75rem;
    color: #9ca3af;
    margin: 0 0 4px;
}

.field-input-wrap {
    width: 100%;
}

.field-input {
    width: 100%;
    border: 1px solid #d1d5db;
    border-radius: 6px;
    padding: 6px 10px;
    font-size: 0.875rem;
    outline: none;
    color: #111827;
    font-family: inherit;
    background: #fff;
    box-sizing: border-box;
}

.field-input::placeholder {
    color: #9ca3af;
}

.field-input:focus {
    border-color: #6366f1;
    box-shadow: 0 0 0 1px #6366f1;
}

.checkbox-label {
    display: flex;
    align-items: center;
    gap: 8px;
    font-size: 0.9rem;
    cursor: pointer;
    padding-left: 4px;
}

.field-checkbox {
    width: 16px;
    height: 16px;
    cursor: pointer;
}

.field-error {
    margin-top: 4px;
    font-size: 0.8rem;
    color: #b91c1c;
    padding-left: 4px;
}

.submit-error {
    color: #b91c1c;
    font-size: 0.875rem;
    margin-bottom: 12px;
}

.btn-submit {
    margin-top: 20px;
    padding: 12px 32px;
    background: var(--accent, #4f46e5);
    color: #fff;
    border: none;
    border-radius: 8px;
    font-size: 0.95rem;
    font-weight: 600;
    cursor: pointer;
    width: 100%;
}

.btn-submit:disabled {
    opacity: 0.6;
    cursor: not-allowed;
}

.btn-submit:hover:not(:disabled) {
    opacity: 0.9;
}

.file-upload-area {
    display: flex;
    flex-direction: column;
    gap: 8px;
}

.file-upload-label {
    display: inline-flex;
    align-items: center;
    cursor: pointer;
}

.file-upload-input {
    display: none;
}

.file-upload-btn {
    padding: 6px 16px;
    border: 1px solid #dadce0;
    border-radius: 6px;
    font-size: 0.875rem;
    color: #374151;
    background: #f9fafb;
    cursor: pointer;
    transition: background 0.15s;
}

.file-upload-btn:hover {
    background: #f3f4f6;
}

.file-list {
    display: flex;
    flex-wrap: wrap;
    gap: 6px;
}

.file-tag {
    padding: 2px 10px;
    background: #ede9fe;
    color: #4f46e5;
    border-radius: 12px;
    font-size: 0.8rem;
}

.ml-display {
    display: flex;
    align-items: center;
    gap: 6px;
    flex-wrap: wrap;
    padding: 6px 4px;
    border-bottom: 1px solid #dadce0;
    cursor: pointer;
    min-height: 36px;
}
.ml-display:hover {
    border-bottom-color: #9ca3af;
}
.ml-placeholder {
    font-size: 0.9rem;
    color: #9aa0a6;
    flex: 1;
}
.ml-tag {
    font-size: 0.8rem;
    background: #e0e7ff;
    color: #3730a3;
    padding: 2px 10px;
    border-radius: 12px;
    font-weight: 500;
}
.ml-chevron {
    width: 14px;
    height: 14px;
    color: #9ca3af;
    margin-left: auto;
    flex-shrink: 0;
}
.ml-dropdown {
    position: absolute;
    top: calc(100% + 4px);
    left: 0;
    z-index: 100;
    background: #fff;
    border: 1px solid #e5e7eb;
    border-radius: 8px;
    box-shadow: 0 4px 16px rgba(0, 0, 0, 0.1);
    min-width: 200px;
    width: 100%;
    max-height: 220px;
    overflow-y: auto;
    padding: 4px 0;
}
.ml-option {
    display: flex;
    align-items: center;
    padding: 7px 12px;
    cursor: pointer;
    font-size: 0.875rem;
    color: #374151;
}
.ml-option:hover {
    background: #f9fafb;
}
.ml-option--selected {
    background: #eff6ff;
}
.ml-check {
    margin-left: auto;
    color: #3b82f6;
    font-size: 0.8rem;
}
.ml-empty {
    padding: 10px 12px;
    font-size: 0.85rem;
    color: #9ca3af;
}
</style>
