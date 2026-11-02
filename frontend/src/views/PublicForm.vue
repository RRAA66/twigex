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
            <div v-if="configChanged" class="config-changed-banner">
                {{ t("projects.form_view.config_changed") }}
            </div>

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
                <div class="honeypot-field" aria-hidden="true">
                    <label :for="honeypotId">{{ t("projects.form_view.honeypot_label") }}</label>
                    <input
                        :id="honeypotId"
                        v-model="honeypot"
                        type="text"
                        tabindex="-1"
                        autocomplete="off"
                    />
                </div>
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

                        <FormMasterLinkPicker
                            v-if="fieldType(field) === 'master-link'"
                            v-model="values[field.header_name]"
                            :tables="form.link_tables || []"
                            :placeholder="
                                field.placeholder ||
                                t('projects.form_view.placeholder.select_table')
                            "
                        />
                        <FormFieldInput
                            v-else
                            :type="fieldType(field)"
                            :field="field"
                            v-model="values[field.header_name]"
                            :token="route.params.token"
                            :linkedId="field.linked_id"
                            :parentTableId="field.parent_table_id || field.linked_id"
                            :members="formMembers"
                            @files-selected="(files) => handleFileSelected(field, files)"
                        />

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
import { ref, computed, onMounted, onUnmounted } from "vue";
import { useRoute, useRouter } from "vue-router";
import { hasSessionCookie } from "@/utils/utils";
import formService from "@/services/formService";
import { t } from "@/i18n/index.js";
import { initialize as initializeWs, close as closeWs, onProjectChange } from "@/js/websocket";
import { usePublicFormSubmit } from "@/composables/projects/usePublicFormSubmit";
import FormFieldInput from "@/components/Projects/FormFieldInput.vue";
import FormMasterLinkPicker from "@/components/Projects/FormMasterLinkPicker.vue";
import { isFieldVisible } from "@/utils/projects/forms";

const route = useRoute();
const router = useRouter();
const {
    submitting,
    submitError,
    fieldErrors,
    fieldType,
    honeypot,
    submitForm: submitPublicForm,
} = usePublicFormSubmit();

const honeypotId = `form-hp-${Math.random().toString(36).slice(2)}`;

const loading = ref(true);
const error = ref(null);
const form = ref(null);
const configChanged = ref(false);
const values = ref({});
const submitted = ref(false);
const formMembers = ref([]);
const fileSelections = ref({}); // header_name -> File[]

function handleFileSelected(field, files) {
    fileSelections.value[field.header_name] = files;
}

const accentStyle = computed(() => ({
    "--accent": form.value?.accent_color || "#4f46e5",
}));

const visibleFields = computed(() =>
    (form.value?.fields || []).filter(
        (f) => f.visible !== false && isFieldVisible(f, values.value),
    ),
);

// Public form pages require a login now (see GetFormByToken on the backend),
// so this page's viewer is a real workspace member and can share the same
// WebSocket connection/hub as the rest of the app, the same as App Builder's
// public page does.
async function onFormConfigChanged() {
    configChanged.value = true;
    const res = await formService.getPublicForm(route.params.token);

    if (res?.data) {
        form.value = res.data;
        formMembers.value = res.data.members || [];
    }
}

let stopProjectChange = null;

onMounted(async () => {
    try {
        const res = await formService.getPublicForm(route.params.token);
        const data = res.data;

        if (data.requires_login && !hasSessionCookie()) {
            router.replace({ name: "login", query: { redirect: route.fullPath } });

            return;
        }

        form.value = data;
        formMembers.value = data.members || [];
        if (!data.active) {
            error.value = t.value("projects.form_view.form_inactive");
        }

        initializeWs({ chat: false });
        stopProjectChange = onProjectChange((change) => {
            if (
                change.type === "FORM_CONFIG_CHANGED" &&
                change.workspace_id === form.value?.workspace_id
            ) {
                onFormConfigChanged();
            }
        });
    } catch (err) {
        if (err?.response?.status === 401) {
            router.replace({ name: "login", query: { redirect: route.fullPath } });

            return;
        }

        error.value = t.value("projects.form_view.form_not_found");
    } finally {
        loading.value = false;
    }
});

onUnmounted(() => {
    stopProjectChange?.();
    closeWs();
});

async function submitForm() {
    const task = await submitPublicForm(
        route.params.token,
        visibleFields.value,
        values.value,
        fileSelections.value,
    );

    if (task) submitted.value = true;
}
</script>

<style scoped>
.honeypot-field {
    position: absolute;
    left: -9999px;
    width: 1px;
    height: 1px;
    overflow: hidden;
}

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

.config-changed-banner {
    margin: 24px 40px 0;
    padding: 12px 16px;
    border-radius: 6px;
    background: #fffbeb;
    border: 1px solid #fde68a;
    color: #92400e;
    font-size: 0.85rem;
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
</style>
