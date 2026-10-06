<!--
Copyright (c) 2022 Twigex, SIA.
SPDX-License-Identifier: AGPL-3.0-only
-->
<template>
    <div v-if="!settingsStore.getLicenseFeature('app_builder_forms')" class="p-3">
        <LicensePurchase :feature="'app_builder_forms'" />
    </div>
    <div v-else-if="isLoading" class="flex items-center justify-center h-full">
        <div
            class="animate-spin rounded-full h-8 w-8 border-2 border-indigo-600 border-t-transparent"
        ></div>
    </div>
    <div v-else class="form-page">
        <!-- Top bar -->
        <div class="form-topbar">
            <div class="form-topbar-left">
                <span class="form-view-name">{{
                    formData.name || t("projects.form_view.new_form")
                }}</span>
            </div>
            <div class="form-topbar-tabs">
                <button
                    :class="['tab-btn', activeTab === 'build' && 'tab-btn--active']"
                    @click="activeTab = 'build'"
                >
                    {{ t("projects.form_view.tab.build") }}
                </button>
                <button
                    :class="['tab-btn', activeTab === 'preview' && 'tab-btn--active']"
                    @click="
                        activeTab = 'preview';
                        previewValues = {};
                        previewSubmitted = false;
                    "
                >
                    {{ t("projects.form_view.tab.preview") }}
                </button>
                <button
                    :class="['tab-btn', activeTab === 'submissions' && 'tab-btn--active']"
                    @click="
                        activeTab = 'submissions';
                        loadSubmissions();
                    "
                >
                    {{ t("projects.form_view.tab.submissions") }}
                </button>
            </div>
            <div class="form-topbar-right">
                <button
                    v-if="formData.public_token"
                    class="btn-share"
                    @click="shareModalOpen = true"
                >
                    {{ t("projects.form_view.action.share") }}
                </button>
                <div v-if="formData.id" class="btn-group">
                    <button class="btn-group-primary" @click="doSave" :disabled="saving">
                        {{
                            saving
                                ? t("projects.form_view.action.saving")
                                : t("projects.form_view.action.update")
                        }}
                    </button>
                    <button class="btn-group-secondary" @click="saveAsNew" :disabled="saving">
                        {{ t("projects.form_view.action.save_as_new") }}
                    </button>
                </div>
                <button v-else class="btn-save" @click="saveForm" :disabled="saving">
                    {{
                        saving
                            ? t("projects.form_view.action.saving")
                            : t("projects.form_view.action.save")
                    }}
                </button>
            </div>
        </div>

        <!-- BUILD TAB -->
        <div v-if="activeTab === 'build'" class="build-layout">
            <!-- Form builder (full width, no sidebar) -->
            <div class="form-builder">
                <!-- Form header card -->
                <div class="form-header-card" :style="accentStyle">
                    <div
                        v-if="formData.cover_image"
                        class="form-header-cover"
                        :class="{ 'form-header-cover--reposition': repositionMode }"
                        @mousedown="onReposDragStart"
                        @mousemove="onReposDragMove"
                        @mouseup="onReposDragEnd"
                        @mouseleave="onReposDragEnd"
                        @touchstart.passive="onReposDragStart"
                        @touchmove.prevent="onReposDragMove"
                        @touchend="onReposDragEnd"
                    >
                        <img
                            :src="coverImageUrl"
                            alt="cover"
                            :style="{ objectPosition: `50% ${formData.cover_position ?? 50}%` }"
                            draggable="false"
                        />
                        <div class="cover-reposition-bar">
                            <button
                                v-if="!repositionMode"
                                class="btn-reposition"
                                @click.stop="startReposition"
                            >
                                {{ t("projects.form_view.action.reposition") }}
                            </button>
                            <button
                                v-else
                                class="btn-reposition btn-reposition--done"
                                @click.stop="doneReposition"
                            >
                                {{ t("projects.form_view.action.done") }}
                            </button>
                        </div>
                    </div>
                    <div class="form-header-body">
                        <img
                            v-if="formData.logo"
                            :src="logoUrl"
                            class="form-header-logo"
                            alt="logo"
                        />
                        <div class="form-meta-inputs">
                            <input
                                v-model="formData.title"
                                class="form-name-large"
                                :placeholder="t('projects.form_view.placeholder.form_title')"
                            />
                            <textarea
                                v-model="formData.description"
                                class="form-desc"
                                :placeholder="t('projects.form_view.placeholder.form_description')"
                                rows="2"
                            />
                        </div>
                    </div>
                </div>

                <!-- Form fields — App Builder compact rows -->
                <draggable
                    :list="formFields"
                    item-key="header_id"
                    handle=".drag-handle"
                    class="fv-field-list"
                    @end="reorderFields"
                >
                    <template #item="{ element }">
                        <div class="fv-field-item">
                            <!-- Collapsed row -->
                            <div
                                class="fv-field-header"
                                @click="toggleExpanded(element.header_name)"
                            >
                                <div class="fv-field-header-left">
                                    <span class="drag-handle fv-drag-handle">⠿</span>
                                    <svg
                                        class="fv-chevron"
                                        :class="{
                                            'fv-chevron--open':
                                                expandedField === element.header_name,
                                        }"
                                        xmlns="http://www.w3.org/2000/svg"
                                        fill="none"
                                        viewBox="0 0 24 24"
                                        stroke-width="2"
                                        stroke="currentColor"
                                    >
                                        <path
                                            stroke-linecap="round"
                                            stroke-linejoin="round"
                                            d="m8.25 4.5 7.5 7.5-7.5 7.5"
                                        />
                                    </svg>
                                    <span
                                        class="fv-field-name"
                                        :class="{
                                            'fv-field-name--hidden': element.visible === false,
                                        }"
                                    >
                                        {{ element.label || getHeaderName(element.header_id) }}
                                    </span>
                                    <span v-if="element.required" class="fv-required-dot">*</span>
                                </div>
                                <button
                                    v-if="element.header_name !== 'name'"
                                    class="fv-toggle"
                                    :class="{ 'fv-toggle--on': !!element.visible }"
                                    @click.stop="element.visible = !element.visible"
                                >
                                    <span
                                        class="fv-toggle-thumb"
                                        :class="{
                                            'fv-toggle-thumb--on': element.visible !== false,
                                        }"
                                    />
                                </button>
                            </div>
                            <!-- Expanded panel -->
                            <div
                                v-if="expandedField === element.header_name"
                                class="fv-field-panel"
                            >
                                <div class="fv-panel-field fv-panel-field--full">
                                    <label class="fv-panel-label">{{
                                        t("projects.form_view.field.label")
                                    }}</label>
                                    <input
                                        :value="element.label"
                                        @input="element.label = $event.target.value"
                                        class="fv-panel-input"
                                        :placeholder="getHeaderName(element.header_id)"
                                    />
                                </div>
                                <div class="fv-panel-field fv-panel-field--full">
                                    <label class="fv-panel-label">{{
                                        t("projects.form_view.field.placeholder_label")
                                    }}</label>
                                    <input
                                        :value="element.placeholder"
                                        @input="element.placeholder = $event.target.value"
                                        class="fv-panel-input"
                                        :placeholder="
                                            t('projects.form_view.placeholder.your_answer')
                                        "
                                    />
                                </div>
                                <div class="fv-panel-2col">
                                    <div class="fv-panel-field">
                                        <label class="fv-panel-label">{{
                                            t("projects.form_view.field.column_width")
                                        }}</label>
                                        <select
                                            :value="element.column_position || 'full'"
                                            @change="element.column_position = $event.target.value"
                                            class="fv-panel-input"
                                        >
                                            <option value="full">
                                                {{ t("projects.form_view.field.col_full") }}
                                            </option>
                                            <option value="left">
                                                {{ t("projects.form_view.field.col_left") }}
                                            </option>
                                            <option value="right">
                                                {{ t("projects.form_view.field.col_right") }}
                                            </option>
                                        </select>
                                    </div>
                                    <div class="fv-panel-check-col">
                                        <label class="fv-panel-check">
                                            <input
                                                type="checkbox"
                                                :checked="
                                                    element.required ||
                                                    element.header_name === 'name'
                                                "
                                                :disabled="element.header_name === 'name'"
                                                @change="element.required = $event.target.checked"
                                            />
                                            {{ t("projects.form_view.required") }}
                                        </label>
                                    </div>
                                </div>
                            </div>
                        </div>
                    </template>
                </draggable>

                <div v-if="formFields.length === 0" class="empty-form-hint">
                    {{ t("projects.form_view.empty_form_hint") }}
                </div>
            </div>

            <!-- Right: form settings panel -->
            <div class="settings-panel">
                <!-- Form settings (always visible below) -->
                <div class="form-settings-section">
                    <div class="settings-panel-title">
                        {{ t("projects.form_view.settings.title") }}
                    </div>
                    <div class="settings-group settings-group--row">
                        <label class="settings-label">{{
                            t("projects.form_view.settings.active")
                        }}</label>
                        <input type="checkbox" v-model="formData.active" />
                    </div>
                    <div class="settings-group settings-group--row">
                        <label class="settings-label">{{
                            t("projects.form_view.settings.requires_login")
                        }}</label>
                        <input type="checkbox" v-model="formData.requires_login" />
                    </div>
                    <div class="settings-group">
                        <label class="settings-label">{{
                            t("projects.form_view.settings.accent_color")
                        }}</label>
                        <input
                            type="color"
                            v-model="formData.accent_color"
                            class="settings-color"
                        />
                    </div>

                    <div class="settings-group">
                        <label class="settings-label">{{
                            t("projects.form_view.settings.cover_image")
                        }}</label>
                        <div v-if="formData.cover_image" class="img-preview-row">
                            <img :src="coverImageUrl" class="img-thumb" alt="cover" />
                            <button
                                class="btn-img-remove"
                                @click="removeCoverImage"
                                :title="t('projects.form_view.action.remove')"
                            >
                                x
                            </button>
                        </div>
                        <label
                            class="btn-img-upload"
                            :class="{ 'btn-img-upload--loading': uploadingCover }"
                        >
                            <span>{{
                                uploadingCover
                                    ? t("projects.form_view.action.uploading")
                                    : formData.cover_image
                                      ? t("projects.form_view.action.replace")
                                      : t("projects.form_view.action.upload")
                            }}</span>
                            <input
                                type="file"
                                accept="image/*"
                                style="display: none"
                                @change="onCoverImagePick"
                                :disabled="uploadingCover"
                            />
                        </label>
                    </div>

                    <div class="settings-group">
                        <label class="settings-label">{{
                            t("projects.form_view.settings.logo")
                        }}</label>
                        <div v-if="formData.logo" class="img-preview-row">
                            <img :src="logoUrl" class="img-thumb img-thumb--logo" alt="logo" />
                            <button
                                class="btn-img-remove"
                                @click="removeLogo"
                                :title="t('projects.form_view.action.remove')"
                            >
                                x
                            </button>
                        </div>
                        <label
                            class="btn-img-upload"
                            :class="{ 'btn-img-upload--loading': uploadingLogo }"
                        >
                            <span>{{
                                uploadingLogo
                                    ? t("projects.form_view.action.uploading")
                                    : formData.logo
                                      ? t("projects.form_view.action.replace")
                                      : t("projects.form_view.action.upload")
                            }}</span>
                            <input
                                type="file"
                                accept="image/*"
                                style="display: none"
                                @change="onLogoPick"
                                :disabled="uploadingLogo"
                            />
                        </label>
                    </div>
                </div>
            </div>
        </div>

        <!-- PREVIEW TAB -->
        <div v-if="activeTab === 'preview'" class="preview-layout">
            <!-- Header card -->
            <div class="preview-header-card" :style="accentStyle">
                <div v-if="formData.cover_image" class="preview-cover">
                    <img
                        :src="coverImageUrl"
                        alt="cover"
                        :style="{ objectPosition: `50% ${formData.cover_position ?? 50}%` }"
                    />
                </div>
                <div class="preview-header-body">
                    <img v-if="formData.logo" :src="logoUrl" class="preview-logo" alt="logo" />
                    <h2 class="preview-form-title">
                        {{
                            formData.title || formData.name || t("projects.form_view.untitled_form")
                        }}
                    </h2>
                    <p v-if="formData.description" class="preview-form-desc">
                        {{ formData.description }}
                    </p>
                </div>
            </div>

            <!-- Fields — 2-column grid, respects column_position -->
            <div class="preview-fields-grid">
                <div
                    v-for="(field, index) in visibleFormFields"
                    :key="index"
                    class="preview-field-card"
                    :class="
                        field.column_position === 'left' || field.column_position === 'right'
                            ? ''
                            : 'preview-col-full'
                    "
                >
                    <div class="preview-field-question">
                        {{ field.label || getHeaderName(field.header_id) }}
                        <span v-if="field.required" class="required-star">*</span>
                    </div>
                    <p v-if="field.description" class="preview-field-desc">
                        {{ field.description }}
                    </p>

                    <!-- checkbox -->
                    <div v-if="fieldInputType(field) === 'checkbox'" class="preview-input-wrap">
                        <label class="preview-checkbox-label">
                            <input
                                type="checkbox"
                                v-model="previewValues[index]"
                                class="preview-checkbox"
                            />
                            <span>{{
                                field.placeholder || t("projects.form_view.placeholder.yes")
                            }}</span>
                        </label>
                    </div>

                    <!-- date -->
                    <div v-else-if="fieldInputType(field) === 'date'" class="preview-input-wrap">
                        <FormDatePicker
                            :modelValue="previewValues[index]"
                            :placeholder="
                                field.placeholder || t('projects.form_view.placeholder.pick_date')
                            "
                            confirmLabel="Add"
                            @update:modelValue="previewValues[index] = $event"
                        />
                    </div>

                    <!-- color -->
                    <div v-else-if="fieldInputType(field) === 'color'" class="preview-input-wrap">
                        <input
                            type="color"
                            v-model="previewValues[index]"
                            class="preview-color-input"
                        />
                    </div>

                    <!-- number -->
                    <div v-else-if="fieldInputType(field) === 'number'" class="preview-input-wrap">
                        <input
                            type="number"
                            v-model="previewValues[index]"
                            class="preview-answer-input"
                            :placeholder="
                                field.placeholder || t('projects.form_view.placeholder.number')
                            "
                        />
                        <div class="preview-input-line"></div>
                    </div>

                    <!-- decimal -->
                    <div v-else-if="fieldInputType(field) === 'decimal'" class="preview-input-wrap">
                        <input
                            type="number"
                            step="0.01"
                            v-model="previewValues[index]"
                            class="preview-answer-input"
                            :placeholder="
                                field.placeholder || t('projects.form_view.placeholder.decimal')
                            "
                        />
                        <div class="preview-input-line"></div>
                    </div>

                    <!-- url -->
                    <div v-else-if="fieldInputType(field) === 'url'" class="preview-input-wrap">
                        <input
                            type="url"
                            v-model="previewValues[index]"
                            class="preview-answer-input"
                            :placeholder="
                                field.placeholder || t('projects.form_view.placeholder.url')
                            "
                        />
                        <div class="preview-input-line"></div>
                    </div>

                    <!-- single-select linked -->
                    <div
                        v-else-if="fieldInputType(field) === 'single-select'"
                        class="preview-input-wrap"
                    >
                        <PublicLinkedPicker
                            :token="formData.public_token"
                            :linkedId="field.linked_id || getHeaderByField(field)?.linked_id || ''"
                            :singleSelect="true"
                            :modelValue="previewValues[index]"
                            @update:modelValue="previewValues[index] = $event"
                        />
                        <div class="preview-input-line"></div>
                    </div>

                    <!-- multi-select linked -->
                    <div
                        v-else-if="fieldInputType(field) === 'multi-select'"
                        class="preview-input-wrap"
                    >
                        <PublicLinkedPicker
                            :token="formData.public_token"
                            :linkedId="
                                field.parent_table_id ||
                                getHeaderByField(field)?.parent_table_id ||
                                field.linked_id ||
                                getHeaderByField(field)?.linked_id ||
                                ''
                            "
                            :singleSelect="false"
                            :modelValue="previewValues[index]"
                            @update:modelValue="previewValues[index] = $event"
                        />
                        <div class="preview-input-line"></div>
                    </div>

                    <!-- master link: pick a workspace table -->
                    <div
                        v-else-if="fieldInputType(field) === 'master-link'"
                        class="preview-input-wrap"
                    >
                        <div
                            class="ml-display"
                            @click="masterLinkOpen[index] = !masterLinkOpen[index]"
                        >
                            <span v-if="previewValues[index]" class="ml-tag">
                                {{
                                    masterLinkTables.find((t) => t.id === previewValues[index])
                                        ?.display_name?.Valid &&
                                    masterLinkTables
                                        .find((t) => t.id === previewValues[index])
                                        ?.display_name?.String?.trim()
                                        ? masterLinkTables.find(
                                              (t) => t.id === previewValues[index],
                                          ).display_name.String
                                        : masterLinkTables.find(
                                              (t) => t.id === previewValues[index],
                                          )?.name || previewValues[index]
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
                        <div v-if="masterLinkOpen[index]" class="ml-dropdown">
                            <div
                                v-for="tbl in masterLinkTables"
                                :key="tbl.id"
                                class="ml-option"
                                :class="{ 'ml-option--selected': previewValues[index] === tbl.id }"
                                @click="
                                    previewValues[index] = tbl.id;
                                    masterLinkOpen[index] = false;
                                "
                            >
                                {{
                                    tbl.display_name?.Valid && tbl.display_name?.String?.trim()
                                        ? tbl.display_name.String
                                        : tbl.name
                                }}
                                <span v-if="previewValues[index] === tbl.id" class="ml-check"
                                    >v</span
                                >
                            </div>
                            <div v-if="masterLinkTables.length === 0" class="ml-empty">
                                {{ t("projects.form_view.no_tables_available") }}
                            </div>
                        </div>
                        <div class="preview-input-line"></div>
                    </div>

                    <!-- assignee -->
                    <div
                        v-else-if="fieldInputType(field) === 'assignee'"
                        class="preview-input-wrap"
                    >
                        <FormMemberPicker
                            :workspaceId="route.params.id"
                            :modelValue="previewValues[index] || ''"
                            :placeholder="
                                field.placeholder ||
                                t('projects.form_view.placeholder.select_person')
                            "
                            @update:modelValue="previewValues[index] = $event"
                        />
                    </div>

                    <!-- file -->
                    <div v-else-if="fieldInputType(field) === 'file'" class="preview-input-wrap">
                        <label class="preview-file-label">
                            <input
                                type="file"
                                multiple
                                class="preview-file-input"
                                @change="handlePreviewFileChange(field, index, $event)"
                            />
                            <span class="preview-file-btn">{{
                                t("projects.form_view.action.choose_files")
                            }}</span>
                        </label>
                        <div v-if="previewFileSelections[index]?.length" class="preview-file-list">
                            <span
                                v-for="(f, fi) in previewFileSelections[index]"
                                :key="fi"
                                class="preview-file-tag"
                                >{{ f.name }}</span
                            >
                        </div>
                    </div>

                    <!-- text / default -->
                    <div v-else class="preview-input-wrap">
                        <input
                            type="text"
                            v-model="previewValues[index]"
                            class="preview-answer-input"
                            :placeholder="
                                field.placeholder || t('projects.form_view.placeholder.your_answer')
                            "
                        />
                        <div class="preview-input-line"></div>
                    </div>

                    <p v-if="previewFieldErrors[index]" class="preview-field-error">
                        {{ previewFieldErrors[index] }}
                    </p>
                </div>
            </div>
            <!-- /preview-fields-grid -->

            <!-- Submit card -->
            <div class="preview-submit-card">
                <div v-if="Object.keys(previewFieldErrors).length" class="preview-submit-error">
                    {{ t("projects.form_view.fill_required_fields") }}
                </div>
                <div v-else-if="previewSubmitError" class="preview-submit-error">
                    {{ previewSubmitError }}
                </div>
                <div v-if="previewSubmitted" class="preview-submit-success">
                    {{ t("projects.form_view.test_submitted") }}
                </div>

                <button
                    v-else
                    class="btn-submit-preview"
                    :disabled="previewSubmitting || !formData.public_token"
                    @click="submitPreview"
                >
                    {{
                        previewSubmitting
                            ? t("projects.form_view.action.submitting")
                            : t("projects.form_view.action.submit")
                    }}
                </button>
                <span v-if="!formData.public_token" class="preview-submit-note">{{
                    t("projects.form_view.save_form_first")
                }}</span>
            </div>
        </div>

        <!-- SUBMISSIONS TAB -->
        <div v-if="activeTab === 'submissions'" class="submissions-layout">
            <div v-if="submissions.length === 0" class="no-submissions">
                {{ t("projects.form_view.no_submissions") }}
            </div>
            <table v-else class="submissions-table">
                <thead>
                    <tr>
                        <th>{{ t("projects.form_view.submissions.id") }}</th>
                        <th>{{ t("projects.form_view.submissions.submitted_by") }}</th>
                        <th>{{ t("projects.form_view.submissions.task_id") }}</th>
                        <th>{{ t("projects.form_view.submissions.date") }}</th>
                    </tr>
                </thead>
                <tbody>
                    <tr v-for="sub in submissions" :key="sub.id">
                        <td>{{ sub.id }}</td>
                        <td>
                            <div v-if="sub.submitter_info" class="sub-member">
                                <img
                                    v-if="sub.submitter_info.photo"
                                    :src="userStore.getPhotoSrc(sub.submitter_info.id)"
                                    class="sub-member-avatar"
                                    :alt="sub.submitter_info.name"
                                />
                                <div v-else class="sub-member-avatar sub-member-avatar--initials">
                                    {{
                                        (sub.submitter_info.name?.[0] || "") +
                                        (sub.submitter_info.lastname?.[0] || "")
                                    }}
                                </div>
                                <span
                                    >{{ sub.submitter_info.name }}
                                    {{ sub.submitter_info.lastname }}</span
                                >
                            </div>
                            <span v-else-if="sub.submitted_by" class="sub-unknown">{{
                                sub.submitted_by
                            }}</span>
                            <span v-else class="sub-public-badge">
                                <svg
                                    xmlns="http://www.w3.org/2000/svg"
                                    fill="none"
                                    viewBox="0 0 24 24"
                                    stroke-width="1.5"
                                    stroke="currentColor"
                                    aria-hidden="true"
                                >
                                    <path
                                        stroke-linecap="round"
                                        stroke-linejoin="round"
                                        d="M13.19 8.688a4.5 4.5 0 0 1 1.242 7.244l-4.5 4.5a4.5 4.5 0 0 1-6.364-6.364l1.757-1.757m13.35-.622 1.757-1.757a4.5 4.5 0 0 0-6.364-6.364l-4.5 4.5a4.5 4.5 0 0 0 1.242 7.244"
                                    />
                                </svg>
                                {{ t("projects.form_view.submissions.public_link") }}
                            </span>
                        </td>
                        <td>{{ sub.task_id || "-" }}</td>
                        <td>{{ formatDate(sub.submitted_at) }}</td>
                    </tr>
                </tbody>
            </table>
        </div>

        <!-- Save / name dialog -->
        <TransitionRoot appear :show="nameDialogOpen" as="template">
            <Dialog as="div" @close="nameDialogOpen = false" class="relative z-50">
                <TransitionChild
                    as="template"
                    enter="duration-300 ease-out"
                    enter-from="opacity-0"
                    enter-to="opacity-100"
                    leave="duration-200 ease-in"
                    leave-from="opacity-100"
                    leave-to="opacity-0"
                >
                    <div class="fixed inset-0 bg-black/25" />
                </TransitionChild>
                <div class="fixed inset-0 overflow-y-auto">
                    <div class="flex min-h-full items-center justify-center p-4 text-center">
                        <TransitionChild
                            as="template"
                            enter="duration-300 ease-out"
                            enter-from="opacity-0 scale-95"
                            enter-to="opacity-100 scale-100"
                            leave="duration-200 ease-in"
                            leave-from="opacity-100 scale-100"
                            leave-to="opacity-0 scale-95"
                        >
                            <DialogPanel
                                class="w-full max-w-md transform overflow-hidden rounded-2xl bg-white p-6 text-left align-middle shadow-xl transition-all"
                            >
                                <DialogTitle
                                    as="h3"
                                    class="text-lg font-medium leading-6 text-gray-900"
                                >
                                    {{
                                        saveAsNewMode
                                            ? t("projects.form_view.dialog.save_as_new_title")
                                            : t("projects.form_view.dialog.create_title")
                                    }}
                                </DialogTitle>
                                <div class="mt-4">
                                    <input
                                        v-model="newFormName"
                                        ref="nameInputRef"
                                        type="text"
                                        class="block w-full rounded-md border-0 py-1.5 text-gray-900 shadow-sm ring-1 ring-inset ring-gray-300 placeholder:text-gray-400 focus:ring-2 focus:ring-inset focus:ring-indigo-600 sm:text-sm sm:leading-6"
                                        :placeholder="t('projects.form_view.dialog.placeholder')"
                                        @keyup.enter="confirmSave"
                                    />
                                </div>
                                <div class="mt-6 flex justify-end">
                                    <button
                                        type="button"
                                        class="inline-flex justify-center rounded-md border border-transparent bg-blue-100 px-4 py-2 text-sm font-medium text-blue-900 hover:bg-blue-200 focus:outline-none"
                                        @click="confirmSave"
                                        :disabled="saving"
                                    >
                                        {{
                                            saving
                                                ? t("projects.form_view.action.saving")
                                                : saveAsNewMode
                                                  ? t("projects.form_view.action.save_as_new")
                                                  : t("projects.form_view.dialog.create_btn")
                                        }}
                                    </button>
                                </div>
                            </DialogPanel>
                        </TransitionChild>
                    </div>
                </div>
            </Dialog>
        </TransitionRoot>

        <!-- Share modal -->
        <div v-if="shareModalOpen" class="modal-overlay" @click.self="shareModalOpen = false">
            <div class="share-modal">
                <div class="share-modal-title">{{ t("projects.form_view.share.title") }}</div>
                <div class="share-modal-desc">{{ t("projects.form_view.share.desc") }}</div>
                <div class="share-link-row">
                    <input :value="publicFormUrl" readonly class="share-link-input" />
                    <button class="btn-copy" @click="copyLink">
                        {{ t("projects.form_view.action.copy") }}
                    </button>
                </div>
                <button class="btn-close-modal" @click="shareModalOpen = false">
                    {{ t("projects.form_view.action.close") }}
                </button>
            </div>
        </div>
    </div>
</template>

<script setup>
import { ref, computed, onMounted, watch, nextTick } from "vue";
import { Dialog, DialogPanel, DialogTitle, TransitionChild, TransitionRoot } from "@headlessui/vue";
import draggable from "vuedraggable";
import { useRoute } from "vue-router";
import { useAlertStore } from "@/store/alerts";
import { useWorkspaceStore } from "@/store/workspaces";
import { useUserStore } from "@/store/user";
import workspaceService from "@/services/workspaceService";
import formService from "@/services/formService";
import { extractErrorMessage } from "@/utils/errors";
import { useSettingsStore } from "@/store/settings";
import LicensePurchase from "@/components/Settings/LicensePurchase.vue";
import { t } from "@/i18n/index.js";
import PublicLinkedPicker from "@/components/Projects/PublicLinkedPicker.vue";
import FormMemberPicker from "@/components/Projects/FormMemberPicker.vue";
import FormDatePicker from "@/components/Projects/FormDatePicker.vue";

const route = useRoute();

const alertStore = useAlertStore();
const workspaceStore = useWorkspaceStore();
const userStore = useUserStore();
const settingsStore = useSettingsStore();

const saving = ref(false);
const activeTab = ref("build");
const shareModalOpen = ref(false);
const expandedField = ref(null);

function toggleExpanded(headerId) {
    expandedField.value = expandedField.value === headerId ? null : headerId;
}
const submissions = ref([]);
const previewValues = ref({});
const masterLinkOpen = ref({});
const previewSubmitting = ref(false);
const previewSubmitted = ref(false);
const previewFileSelections = ref({});
const previewSubmitError = ref(null);
const previewFieldErrors = ref({});
const allHeaders = ref([]);
const isLoading = ref(true);

const formData = ref({
    id: "",
    workspace_id: route.params.id,
    table_id: route.params.tid,
    name: "",
    title: "",
    description: "",
    cover_image: "",
    cover_position: 50,
    logo: "",
    accent_color: "#4f46e5",
    public_token: "",
    requires_login: false,
    active: true,
    created_by: "",
});

// Form fields (WorkspaceFormField objects)
const formFields = ref([]);

const accentStyle = computed(() => ({
    borderTopColor: formData.value.accent_color || "#4f46e5",
}));

// Available tables for master-link fields, same filter as MasterLinkDialog.
const masterLinkTables = computed(() => {
    const tables = workspaceStore.getWorkspaceTables || [];
    const currentTableId = route.params.tid;
    return tables.filter(
        (t) =>
            t &&
            t.id &&
            t.id !== currentTableId &&
            !t.single_select &&
            (!t.parent_table_id || t.parent_table_id === ""),
    );
});

const coverImageUrl = computed(() =>
    formData.value.cover_image ? `/api/workspaces/file/${formData.value.cover_image}` : null,
);

const logoUrl = computed(() =>
    formData.value.logo ? `/api/workspaces/file/${formData.value.logo}` : null,
);

const visibleFormFields = computed(() => formFields.value.filter((f) => !!f.visible));

const publicFormUrl = computed(() => {
    if (!formData.value.public_token) return "";
    const base = window.location.origin;
    return `${base}/forms/public/${formData.value.public_token}`;
});

const DEFAULT_FIELD_NAMES = {
    id: "projects.grid_view.id",
    name: "projects.grid_view.name",
    status: "projects.grid_view.status",
    assignee: "projects.grid_view.assignee",
    description: "projects.grid_view.description",
    start_date: "projects.grid_view.start_date",
    due_date: "projects.grid_view.due_date",
    created_at: "projects.grid_view.created_at",
    updated_at: "projects.grid_view.updated_at",
    created_by: "projects.grid_view.created_by",
};

function resolveDisplayName(h) {
    if (!h) return "";
    if (DEFAULT_FIELD_NAMES[h.name]) return t.value(DEFAULT_FIELD_NAMES[h.name]);
    return h.display_name || h.name;
}

function getHeaderName(headerId) {
    const h = allHeaders.value.find((h) => h.id === headerId);
    return h ? resolveDisplayName(h) : headerId;
}

function getHeader(headerId) {
    return allHeaders.value.find((h) => h.id === headerId) || null;
}

// Look up header by field object. Falls back to header_name if header_id is empty (Go omitempty).
function getHeaderByField(field) {
    if (!field) return null;
    if (field.header_id) {
        const h = allHeaders.value.find((h) => h.id === field.header_id);
        if (h) return h;
    }
    if (field.header_name) {
        return allHeaders.value.find((h) => h.name === field.header_name) || null;
    }
    return null;
}

function fieldInputType(field) {
    const h = typeof field === "string" ? getHeader(field) : getHeaderByField(field);
    if (!h) return "text";
    if (h.header_type === "TINYINT") return "checkbox";
    if (h.header_type === "DATE") return "date";
    if (h.header_usage === "default_date" || ["start_date", "due_date"].includes(h.header_name))
        return "date";
    if (h.header_usage === "assignee" || h.header_usage === "default_assignee") return "assignee";
    if (h.header_usage === "url") return "url";
    if (h.header_usage === "color" || h.header_name === "color") return "color";
    if (h.header_usage === "master link") return "master-link";
    if (h.linked_id && h.linked_id !== "" && h.single_select) return "single-select";
    if (h.linked_id && h.linked_id !== "" && !h.single_select) return "multi-select";
    if (h.header_usage === "number" || h.header_type === "INT" || h.header_type === "BIGINT")
        return "number";
    if (h.header_usage === "decimal" || h.header_type === "DECIMAL") return "decimal";
    if (h.header_usage === "file") return "file";
    return "text";
}

function reorderFields() {
    formFields.value.forEach((f, i) => {
        f.sort_order = i;
    });
}

const nameDialogOpen = ref(false);
const newFormName = ref("");
const nameInputRef = ref(null);
const saveAsNewMode = ref(false);
const uploadingCover = ref(false);
const uploadingLogo = ref(false);

const pendingUpload = ref(null);

async function uploadFormImage(type, file) {
    if (!formData.value.id) {
        pendingUpload.value = { type, file };
        saveForm();
        return;
    }
    const uploading = type === "cover" ? uploadingCover : uploadingLogo;
    uploading.value = true;
    try {
        const res = await formService.uploadFormImage(
            formData.value.workspace_id,
            formData.value.table_id,
            formData.value.id,
            file,
        );
        if (type === "cover") {
            formData.value.cover_image = res.data.filename;
        } else {
            formData.value.logo = res.data.filename;
        }
        // Auto-save so the image is immediately persisted to the DB
        await doSave();
    } catch (err) {
        alertStore.showError(extractErrorMessage(err));
    } finally {
        uploading.value = false;
    }
}

function onCoverImagePick(e) {
    const file = e.target.files?.[0];
    if (file) uploadFormImage("cover", file);
    e.target.value = "";
}

function onLogoPick(e) {
    const file = e.target.files?.[0];
    if (file) uploadFormImage("logo", file);
    e.target.value = "";
}

function removeCoverImage() {
    formData.value.cover_image = "";
}

function removeLogo() {
    formData.value.logo = "";
}

// Cover image drag-to-reposition
const repositionMode = ref(false);
const reposDragStart = ref(null); // { y, position }

function startReposition() {
    repositionMode.value = true;
}

function doneReposition() {
    repositionMode.value = false;
}

function onReposDragStart(e) {
    if (!repositionMode.value) return;
    const clientY = e.touches ? e.touches[0].clientY : e.clientY;
    reposDragStart.value = { y: clientY, position: formData.value.cover_position ?? 50 };
    e.preventDefault();
}

function onReposDragMove(e) {
    if (!repositionMode.value || !reposDragStart.value) return;
    const clientY = e.touches ? e.touches[0].clientY : e.clientY;
    const el = e.currentTarget;
    const imgH = el.querySelector("img")?.naturalHeight || 400;
    const containerH = el.offsetHeight || 160;
    const ratio = containerH / imgH;
    const delta = clientY - reposDragStart.value.y;
    const percentDelta = (delta / containerH) * 100 * ratio;
    const newPos = Math.min(100, Math.max(0, reposDragStart.value.position - percentDelta));
    formData.value.cover_position = Math.round(newPos);
    e.preventDefault();
}

function onReposDragEnd() {
    reposDragStart.value = null;
}

function saveForm() {
    // New form. Ask for a name first via dialog.
    if (!formData.value.id) {
        saveAsNewMode.value = false;
        newFormName.value = "";
        nameDialogOpen.value = true;
        nextTick(() => nameInputRef.value?.focus());
        return;
    }
    doSave();
}

function saveAsNew() {
    saveAsNewMode.value = true;
    newFormName.value = "";
    nameDialogOpen.value = true;
    nextTick(() => nameInputRef.value?.focus());
}

async function confirmSave() {
    if (!newFormName.value.trim()) return;
    nameDialogOpen.value = false;
    if (saveAsNewMode.value) {
        saveAsNewMode.value = false;
        // Create a brand-new form: clear the ID so doSave() takes the create path
        formData.value.id = "";
        formData.value.name = newFormName.value.trim();
        // Also clear field IDs so the backend assigns new ones
        formFields.value = formFields.value.map((f) => ({ ...f, id: "", form_id: "" }));
        await doSave();
    } else {
        formData.value.name = newFormName.value.trim();
        await doSave();
    }
}

async function doSave() {
    saving.value = true;
    try {
        const payload = {
            form: { ...formData.value },
            fields: formFields.value.map((f, i) => ({ ...f, sort_order: i })),
        };

        let response;
        if (formData.value.id) {
            response = await formService.updateForm(
                route.params.id,
                route.params.tid,
                formData.value.id,
                payload.form,
                payload.fields,
            );
        } else {
            response = await formService.createForm(
                route.params.id,
                route.params.tid,
                payload.form,
                payload.fields,
            );
        }

        const saved = response.data;
        const wasNew = !formData.value.id;
        formData.value = {
            id: saved.id || "",
            workspace_id: saved.workspace_id || route.params.id,
            table_id: saved.table_id || route.params.tid,
            name: saved.name || "",
            title: saved.title || "",
            description: saved.description || "",
            cover_image: saved.cover_image || "",
            cover_position: saved.cover_position ?? 50,
            logo: saved.logo || "",
            accent_color: saved.accent_color || "#4f46e5",
            public_token: saved.public_token || "",
            requires_login: saved.requires_login || false,
            active: saved.active !== undefined ? saved.active : true,
            created_by: saved.created_by || "",
        };
        if (Array.isArray(saved.fields) && saved.fields.length > 0) {
            formFields.value = saved.fields;
        }

        // Update the URL to reflect the new form ID without triggering a Vue Router
        // navigation (which would remount the component and wipe formData/formFields).
        if (wasNew && saved.id) {
            window.history.replaceState({}, "", `${route.path}/view/${saved.id}`);
            if (pendingUpload.value) {
                const { type, file } = pendingUpload.value;
                pendingUpload.value = null;
                uploadFormImage(type, file);
            }
        }

        // Refresh the view list from the API so TopNavigation always shows the
        // new/renamed form. This also resolves any race with addToView which
        // might otherwise overwrite our optimistic store update.
        try {
            const wsRes = await workspaceService.getWorkspaceNav(route.params.id);
            const workspace = wsRes.data;
            let table = workspace?.tables?.find((t) => t.id === route.params.tid);
            if (!table && Array.isArray(workspace?.folders)) {
                for (const folder of workspace.folders) {
                    table = folder.tables?.find((t) => t.id === route.params.tid);
                    if (table) break;
                }
            }
            if (table) {
                const gridView =
                    Array.isArray(table.options) && table.options.length > 0
                        ? { ...table.options[0], name: "Grid View" }
                        : null;
                workspaceStore.setViewTypes([
                    ...(gridView ? [gridView] : []),
                    ...(table.views || []),
                ]);
            }
        } catch (_e) {
            // Non-fatal: view list will update correctly on next navigation
        }

        workspaceStore.setSelectedView(formData.value.name);
        alertStore.showSuccess(t.value("projects.form_view.success.saved"));
    } catch (err) {
        alertStore.showError(extractErrorMessage(err));
    } finally {
        saving.value = false;
    }
}

async function loadSubmissions() {
    if (!formData.value.id) return;
    try {
        const res = await formService.getSubmissions(
            route.params.id,
            route.params.tid,
            formData.value.id,
        );
        submissions.value = res.data || [];
    } catch (err) {
        alertStore.showError(extractErrorMessage(err));
    }
}

async function submitPreview() {
    previewSubmitError.value = null;
    previewFieldErrors.value = {};
    previewSubmitted.value = false;

    const visibleFields = formFields.value.filter((f) => f.visible !== false);

    // Validate required
    for (const field of visibleFields) {
        const idx = formFields.value.indexOf(field);
        const val = previewValues.value[idx];
        const empty =
            val === undefined ||
            val === null ||
            val === "" ||
            (Array.isArray(val) && val.length === 0);
        if (field.required && empty) {
            previewFieldErrors.value[idx] = t.value("common.error.required_field");
        }
    }
    if (Object.keys(previewFieldErrors.value).length > 0) return;

    const fields = visibleFields.map((field) => {
        const index = formFields.value.indexOf(field);
        let val = previewValues.value[index];
        if (val && typeof val === "object" && !Array.isArray(val)) {
            val = val.id || val.name || "";
        }
        if (Array.isArray(val)) {
            val = val.map((v) => (v && typeof v === "object" ? v.id || v.name : v)).join(",");
        }
        return { id: field.header_id, name: field.header_name, value: val ?? "" };
    });

    previewSubmitting.value = true;
    try {
        // Upload files first, then replace value with returned file IDs
        for (const field of visibleFields) {
            if (fieldInputType(field) !== "file") continue;
            const index = formFields.value.indexOf(field);
            const files = previewFileSelections.value[index];
            if (!files?.length) continue;
            const res = await formService.uploadPublicFormFiles(formData.value.public_token, files);
            const fieldEntry = fields.find((x) => x.name === field.header_name);
            if (fieldEntry && res.data?.length) {
                fieldEntry.value = res.data.map((m) => m.id).join(",");
            }
        }

        const response = await formService.submitPublicForm(
            formData.value.public_token,
            fields,
            userStore.user?.id || "",
        );
        previewSubmitted.value = true;
        previewValues.value = {};
        previewFileSelections.value = {};

        const ws = workspaceStore.getWebSocket;
        if (ws && response?.data) {
            ws.send(
                JSON.stringify({
                    properties: JSON.stringify({
                        type: "NEW_TASK",
                        client_id: "",
                        task: response.data,
                        workspace_id: formData.value.workspace_id,
                        table_id: formData.value.table_id,
                    }),
                }),
            );
        }
    } catch (e) {
        previewSubmitError.value = extractErrorMessage(e);
    } finally {
        previewSubmitting.value = false;
    }
}

function formatDate(ts) {
    if (!ts) return "-";
    return new Date(ts * 1000).toLocaleString();
}

function copyLink() {
    navigator.clipboard.writeText(publicFormUrl.value);
    alertStore.showSuccess(t.value("projects.form_view.success.link_copied"));
}

async function loadFormData() {
    isLoading.value = true;
    // Always reset before loading so switching between forms never shows stale data
    formData.value = {
        id: "",
        workspace_id: route.params.id,
        table_id: route.params.tid,
        name: "",
        title: "",
        description: "",
        cover_image: "",
        cover_position: 50,
        logo: "",
        accent_color: "#4f46e5",
        public_token: "",
        requires_login: false,
        active: true,
        created_by: "",
    };
    formFields.value = [];

    // Load table headers and populate workspace store so LinkedTableDialog can find tables
    try {
        const res = await workspaceService.getWorkspaceNav(route.params.id);
        const ws = res.data;
        const allTables = [
            ...(ws?.tables || []),
            ...(ws?.folders?.flatMap((f) => f.tables || []) || []),
        ];
        workspaceStore.setWorkspaceTables(allTables);
        const table = allTables.find((t) => t.id === route.params.tid);
        allHeaders.value = table?.headers || [];
    } catch {
        alertStore.showError(t.value("projects.form_view.error.fields_load_failed"));
    }

    // Load existing form if editing
    if (route.params.fid) {
        // Pre-fill the ID so Save always tries to update, even if the load fails
        formData.value.id = route.params.fid;
        try {
            const res = await formService.getForm(
                route.params.id,
                route.params.tid,
                route.params.fid,
            );
            const data = res.data;
            if (data && data.id) {
                formData.value = {
                    id: data.id,
                    workspace_id: data.workspace_id || route.params.id,
                    table_id: data.table_id || route.params.tid,
                    name: data.name || "",
                    title: data.title || "",
                    description: data.description || "",
                    cover_image: data.cover_image || "",
                    cover_position: data.cover_position ?? 50,
                    logo: data.logo || "",
                    accent_color: data.accent_color || "#4f46e5",
                    public_token: data.public_token || "",
                    requires_login: data.requires_login || false,
                    active: data.active !== undefined ? data.active : true,
                    created_by: data.created_by || "",
                };
                formFields.value = (data.fields || []).map((f) => ({
                    ...f,
                    header_name:
                        f.header_name ||
                        allHeaders.value.find((h) => h.id === f.header_id)?.name ||
                        f.header_id,
                }));
            }
        } catch (err) {
            alertStore.showError(extractErrorMessage(err));
        }
    }

    // Merge all table headers into formFields; new ones appear with toggle off.
    syncAllFields();
    isLoading.value = false;
}

function syncAllFields() {
    const SYSTEM_SKIP = new Set(["id", "created_by", "created_at", "updated_at", "deleted_at"]);
    const savedMap = new Map(formFields.value.map((f) => [f.header_name, f]));

    const merged = allHeaders.value
        .filter(
            (h) =>
                !SYSTEM_SKIP.has(h.name) && (h.header_usage || "").toLowerCase() !== "calculations",
        )
        .map((h, i) => {
            const saved = savedMap.get(h.name);
            if (saved) return saved;
            // New field added to table after form was created — toggle off by default.
            return {
                id: "",
                form_id: formData.value.id || "",
                header_id: h.id || h.name,
                header_name: h.name,
                label: resolveDisplayName(h),
                placeholder: "",
                description: "",
                required: h.name === "name",
                visible: h.name === "name",
                sort_order: 9000 + i,
                column_position: "full",
            };
        });

    // Sort saved fields by their stored sort_order, new ones go last.
    merged.sort((a, b) => a.sort_order - b.sort_order);

    // Always enforce name: required + visible.
    const nameField = merged.find((f) => f.header_name === "name");
    if (nameField) {
        nameField.required = true;
        nameField.visible = true;
    }

    formFields.value = merged;
}

function handlePreviewFileChange(_field, index, event) {
    previewFileSelections.value[index] = Array.from(event.target.files || []);
}

onMounted(loadFormData);

watch(
    () => route.params.fid,
    () => loadFormData(),
);

watch(allHeaders, () => {
    syncAllFields();
});
</script>

<style scoped>
.form-page {
    display: flex;
    flex-direction: column;
    height: 100%;
    overflow: hidden;
    background: #fff;
}

.form-topbar {
    display: flex;
    align-items: center;
    gap: 16px;
    padding: 7px 16px;
    background: #fff;
    border-bottom: 1px solid #e5e7eb;
    flex-shrink: 0;
}

.form-topbar-left {
    flex: 1;
}

.form-title-input {
    font-size: 1rem;
    font-weight: 600;
    border: none;
    outline: none;
    background: transparent;
    color: #111;
    min-width: 200px;
}

.form-title-input:focus {
    border-bottom: 1px solid #6366f1;
}

.form-title-input--empty {
    border-bottom: 1px dashed #fca5a5;
}

.form-title-input--empty::placeholder {
    color: #f87171;
}

.form-topbar-tabs {
    display: flex;
    border: 1px solid #e5e7eb;
    border-radius: 6px;
    overflow: hidden;
}

.tab-btn {
    padding: 5px 12px;
    border: none;
    background: #fff;
    cursor: pointer;
    font-size: 12px;
    font-weight: 500;
    color: #6b7280;
}

.tab-btn:hover:not(.tab-btn--active) {
    background: #f9fafb;
}

.tab-btn--active {
    background: #4f46e5;
    color: #fff;
}

.form-topbar-right {
    display: flex;
    gap: 16px;
    align-items: center;
}

.btn-save {
    display: inline-flex;
    align-items: center;
    padding: 5px 12px;
    background: #4f46e5;
    color: #fff;
    border: none;
    border-radius: 6px;
    cursor: pointer;
    font-size: 12px;
    font-weight: 500;
}

.btn-save:hover {
    background: #4338ca;
}
.btn-save:disabled {
    opacity: 0.5;
    cursor: default;
}

.btn-group {
    display: flex;
    border: 1px solid #e5e7eb;
    border-radius: 6px;
    overflow: hidden;
}

.btn-group-primary {
    padding: 5px 12px;
    background: #4f46e5;
    color: #fff;
    border: none;
    font-size: 12px;
    font-weight: 500;
    cursor: pointer;
}
.btn-group-primary:hover {
    background: #4338ca;
}
.btn-group-primary:disabled {
    opacity: 0.5;
    cursor: default;
}

.btn-group-secondary {
    padding: 5px 12px;
    background: #fff;
    color: #374151;
    border: none;
    border-left: 1px solid #e5e7eb;
    font-size: 12px;
    font-weight: 500;
    cursor: pointer;
}
.btn-group-secondary:hover {
    background: #f9fafb;
}
.btn-group-secondary:disabled {
    opacity: 0.5;
    cursor: default;
}

.btn-share {
    display: inline-flex;
    align-items: center;
    padding: 5px 12px;
    background: #fff;
    color: #374151;
    border: 1px solid #e5e7eb;
    border-radius: 6px;
    cursor: pointer;
    font-size: 12px;
    font-weight: 500;
}

.btn-share:hover {
    background: #f9fafb;
}

/* BUILD LAYOUT */
.build-layout {
    display: flex;
    flex: 1;
    overflow: hidden;
}

/* FORM BUILDER CENTER */
.form-builder {
    flex: 1;
    overflow-y: auto;
    padding: 24px;
}

.form-header-card {
    background: #fff;
    border-radius: 8px;
    border: 1px solid #e5e7eb;
    border-top: 4px solid #4f46e5;
    box-shadow: 0 1px 2px 0 rgb(0 0 0 / 0.05);
    padding: 0;
    margin-bottom: 12px;
    overflow: hidden;
}

.form-header-cover {
    width: 100%;
    height: 160px;
    overflow: hidden;
    position: relative;
}

.form-header-cover img {
    width: 100%;
    height: 100%;
    object-fit: cover;
    display: block;
    user-select: none;
}

.form-header-cover--reposition {
    cursor: grab;
}

.form-header-cover--reposition:active {
    cursor: grabbing;
}

.cover-reposition-bar {
    position: absolute;
    bottom: 8px;
    right: 8px;
    display: none;
}

.form-header-cover:hover .cover-reposition-bar {
    display: block;
}

.btn-reposition {
    background: rgba(0, 0, 0, 0.55);
    color: #fff;
    border: none;
    border-radius: 4px;
    padding: 4px 10px;
    font-size: 12px;
    cursor: pointer;
    backdrop-filter: blur(4px);
}

.btn-reposition:hover {
    background: rgba(0, 0, 0, 0.72);
}

.btn-reposition--done {
    background: #4f46e5;
}

.btn-reposition--done:hover {
    background: #4338ca;
}

.form-header-body {
    display: flex;
    flex-direction: column;
    gap: 8px;
    padding: 24px;
}

.form-header-logo {
    width: 56px;
    height: 56px;
    object-fit: contain;
    border-radius: 6px;
    border: 1px solid #e5e7eb;
    background: #f9fafb;
    margin-bottom: 4px;
}

.form-name-large {
    font-size: 1.5rem;
    font-weight: 700;
    border: none;
    outline: none;
    background: transparent;
    color: #111;
    width: 100%;
}

.form-name-large:focus {
    border-bottom: 1px solid #6366f1;
}

.form-desc {
    font-size: 0.9rem;
    color: #6b7280;
    border: none;
    outline: none;
    background: transparent;
    resize: none;
    width: 100%;
    font-family: inherit;
}

/* App Builder-style field list */
.fv-field-list {
    list-style: none;
    margin: 0;
    padding: 0;
    display: flex;
    flex-direction: column;
    gap: 0;
    border: 1px solid #e5e7eb;
    border-radius: 8px;
    overflow: hidden;
    background: #fff;
    box-shadow: 0 1px 2px 0 rgb(0 0 0 / 0.05);
}

.fv-field-item {
    border-bottom: 1px solid #f3f4f6;
}
.fv-field-item:last-child {
    border-bottom: none;
}

.fv-field-header {
    display: flex;
    align-items: center;
    justify-content: space-between;
    padding: 8px 16px;
    cursor: pointer;
    user-select: none;
    background: #fff;
}
.fv-field-header:hover {
    background: #f9fafb;
}

.fv-field-header-left {
    display: flex;
    align-items: center;
    gap: 6px;
    min-width: 0;
    flex: 1;
}

.fv-drag-handle {
    color: #d1d5db;
    cursor: grab;
    font-size: 0.9rem;
    flex-shrink: 0;
}

.drag-handle {
    user-select: none;
}

.fv-chevron {
    width: 12px;
    height: 12px;
    color: #d1d5db;
    flex-shrink: 0;
    transition: transform 0.15s;
}
.fv-chevron--open {
    transform: rotate(90deg);
}

.fv-field-name {
    font-size: 0.875rem;
    color: #374151;
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
}
.fv-field-name--hidden {
    color: #d1d5db;
    text-decoration: line-through;
}

.fv-required-dot {
    color: #f87171;
    font-size: 0.75rem;
    flex-shrink: 0;
}

/* Toggle switch */
.fv-toggle {
    position: relative;
    display: inline-flex;
    height: 16px;
    width: 28px;
    flex-shrink: 0;
    border-radius: 999px;
    border: 2px solid transparent;
    background: #d1d5db;
    transition: background 0.2s;
    cursor: pointer;
    outline: none;
}
.fv-toggle--on {
    background: #4f46e5;
}

.fv-toggle-thumb {
    pointer-events: none;
    display: inline-block;
    height: 12px;
    width: 12px;
    border-radius: 50%;
    background: #fff;
    box-shadow: 0 1px 2px rgba(0, 0, 0, 0.2);
    transform: translateX(0);
    transition: transform 0.2s;
}
.fv-toggle-thumb--on {
    transform: translateX(12px);
}

/* Expanded panel */
.fv-field-panel {
    padding: 4px 16px 12px;
    background: #f9fafb;
    border-top: 1px solid #e5e7eb;
    display: grid;
    grid-template-columns: 1fr 1fr;
    gap: 8px;
}

.fv-panel-field {
    display: flex;
    flex-direction: column;
    gap: 2px;
}
.fv-panel-field--full {
    grid-column: span 2;
}

.fv-panel-label {
    display: block;
    font-size: 0.75rem;
    font-weight: 500;
    color: #6b7280;
    margin-bottom: 2px;
}

.fv-panel-input {
    width: 100%;
    font-size: 0.75rem;
    border: 1px solid #e5e7eb;
    border-radius: 4px;
    padding: 4px 8px;
    outline: none;
    font-family: inherit;
    background: #fff;
    box-sizing: border-box;
    color: #111;
}
.fv-panel-input:focus {
    border-color: #818cf8;
    box-shadow: 0 0 0 1px #818cf8;
}

.fv-panel-2col {
    grid-column: span 2;
    display: grid;
    grid-template-columns: 1fr 1fr;
    gap: 8px;
    align-items: end;
}

.fv-panel-check-col {
    display: flex;
    align-items: flex-end;
    padding-bottom: 2px;
}

.fv-panel-check {
    display: flex;
    align-items: center;
    gap: 6px;
    font-size: 0.75rem;
    color: #374151;
    cursor: pointer;
}

.fv-panel-remove-row {
    grid-column: span 2;
    display: flex;
    justify-content: flex-end;
}

.fv-remove-btn {
    background: none;
    border: none;
    color: #9ca3af;
    font-size: 0.75rem;
    cursor: pointer;
    padding: 2px 6px;
    border-radius: 4px;
}
.fv-remove-btn:hover {
    background: #fee2e2;
    color: #b91c1c;
}

.empty-form-hint {
    text-align: center;
    color: #9ca3af;
    font-size: 0.875rem;
    padding: 40px 0;
}

/* RIGHT SETTINGS PANEL */
.settings-panel {
    width: 240px;
    flex-shrink: 0;
    background: #fff;
    border-left: 1px solid #e5e7eb;
    overflow-y: auto;
    padding: 16px;
}

.settings-hint {
    font-size: 0.78rem;
    color: #9ca3af;
    margin-bottom: 12px;
    line-height: 1.4;
}

.settings-panel-title {
    font-size: 0.75rem;
    font-weight: 600;
    color: #6b7280;
    text-transform: uppercase;
    letter-spacing: 0.05em;
    margin-bottom: 8px;
    padding-bottom: 8px;
    border-bottom: 1px solid #f3f4f6;
}

.settings-group {
    margin-bottom: 14px;
}

.settings-group--row {
    display: flex;
    align-items: center;
    justify-content: space-between;
}

.settings-label {
    display: block;
    font-size: 0.8rem;
    font-weight: 500;
    color: #374151;
    margin-bottom: 4px;
}

.settings-group--row .settings-label {
    margin-bottom: 0;
}

.settings-input {
    width: 100%;
    font-size: 0.8rem;
    border: 1px solid #e5e7eb;
    border-radius: 4px;
    padding: 5px 8px;
    outline: none;
    font-family: inherit;
    resize: vertical;
}

.settings-input:focus {
    border-color: #6366f1;
}

.settings-color {
    width: 100%;
    height: 32px;
    border: 1px solid #e5e7eb;
    border-radius: 4px;
    padding: 2px;
    cursor: pointer;
}

.img-preview-row {
    display: flex;
    align-items: center;
    gap: 8px;
    margin-bottom: 6px;
}

.img-thumb {
    width: 100%;
    max-height: 72px;
    object-fit: cover;
    border-radius: 4px;
    border: 1px solid #e5e7eb;
    flex: 1;
}

.img-thumb--logo {
    width: 48px;
    height: 48px;
    flex: none;
    object-fit: contain;
    background: #f9fafb;
}

.btn-img-remove {
    flex-shrink: 0;
    background: none;
    border: none;
    color: #9ca3af;
    cursor: pointer;
    font-size: 14px;
    padding: 2px 4px;
    line-height: 1;
}

.btn-img-remove:hover {
    color: #ef4444;
}

.btn-img-upload {
    display: inline-flex;
    align-items: center;
    padding: 4px 11px;
    font-size: 12px;
    font-weight: 500;
    border: none;
    border-radius: 5px;
    cursor: pointer;
    color: #4b5563;
    background: #f3f4f6;
    user-select: none;
    opacity: 0.8;
}

.btn-img-upload:hover {
    background: #e5e7eb;
    opacity: 1;
}

.btn-img-upload--loading {
    opacity: 0.6;
    cursor: not-allowed;
}

/* PREVIEW TAB */
.preview-layout {
    flex: 1;
    overflow-y: auto;
    padding: 28px 16px 48px;
    background: #f0f4f9;
    display: flex;
    flex-direction: column;
    align-items: center;
}

.preview-header-card {
    width: 100%;
    max-width: 640px;
    background: #fff;
    border-radius: 12px;
    border-top: 8px solid var(--accent, #4f46e5);
    padding: 0;
    box-shadow:
        0 1px 3px rgba(0, 0, 0, 0.1),
        0 1px 2px rgba(0, 0, 0, 0.06);
    margin-bottom: 12px;
    overflow: hidden;
    flex-shrink: 0;
}

.preview-cover {
    width: 100%;
    height: 160px;
    overflow: hidden;
}

.preview-cover img {
    width: 100%;
    height: 100%;
    object-fit: cover;
    display: block;
}

.preview-header-body {
    padding: 28px 32px 24px;
}

.preview-logo {
    width: 56px;
    height: 56px;
    object-fit: contain;
    border-radius: 6px;
    border: 1px solid #e5e7eb;
    background: #f9fafb;
    margin-bottom: 12px;
    display: block;
}

.preview-form-title {
    font-size: 1.75rem;
    font-weight: 400;
    margin: 0 0 10px;
    color: #202124;
    letter-spacing: -0.01em;
}

.preview-form-desc {
    font-size: 0.9rem;
    color: #5f6368;
    margin: 0;
    line-height: 1.5;
}

.preview-fields-grid {
    display: grid;
    grid-template-columns: 1fr 1fr;
    gap: 8px;
    width: 100%;
    max-width: 640px;
}

.preview-col-full {
    grid-column: span 2;
}

.preview-field-card {
    background: #fff;
    border-radius: 10px;
    padding: 14px 16px;
    box-shadow: 0 1px 3px rgba(0, 0, 0, 0.08);
}

.preview-field-question {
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

.preview-field-desc {
    font-size: 0.75rem;
    color: #9ca3af;
    margin: 0 0 4px;
    line-height: 1.4;
}

.preview-input-wrap {
    position: relative;
    margin-top: 4px;
}

.preview-answer-input {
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

.preview-answer-input::placeholder {
    color: #9ca3af;
}

.preview-answer-input:focus {
    border-color: #6366f1;
    box-shadow: 0 0 0 1px #6366f1;
}

.preview-file-label {
    display: inline-flex;
    align-items: center;
    cursor: default;
}

.preview-file-input {
    display: none;
}

.preview-file-btn {
    padding: 6px 16px;
    border: 1px solid #dadce0;
    border-radius: 6px;
    font-size: 0.875rem;
    color: #374151;
    background: #f9fafb;
    cursor: pointer;
    transition: background 0.15s;
}

.preview-file-btn:hover {
    background: #f3f4f6;
}

.preview-file-list {
    display: flex;
    flex-wrap: wrap;
    gap: 6px;
    margin-top: 8px;
}

.preview-file-tag {
    padding: 2px 10px;
    background: #ede9fe;
    color: #4f46e5;
    border-radius: 12px;
    font-size: 0.8rem;
}

.preview-input-line {
    display: none;
}

.preview-submit-card {
    width: 100%;
    max-width: 640px;
    display: flex;
    flex-direction: column;
    align-items: flex-start;
    gap: 8px;
    padding: 8px 0;
    margin-top: 4px;
    flex-shrink: 0;
}

.btn-submit-preview {
    padding: 7px 20px;
    background: var(--accent, #4f46e5);
    color: #fff;
    border: none;
    border-radius: 6px;
    font-size: 13px;
    font-weight: 500;
    cursor: pointer;
    letter-spacing: 0.01em;
}

.btn-submit-preview:disabled {
    opacity: 0.6;
    cursor: not-allowed;
}

.preview-submit-note {
    font-size: 0.78rem;
    color: #9aa0a6;
}

.preview-field-error {
    margin-top: 4px;
    font-size: 0.8rem;
    color: #b91c1c;
}

.preview-submit-error {
    font-size: 0.85rem;
    color: #b91c1c;
}

.preview-submit-success {
    font-size: 0.9rem;
    color: #065f46;
    font-weight: 500;
}

.preview-checkbox-label {
    display: flex;
    align-items: center;
    gap: 10px;
    font-size: 0.9rem;
    color: #202124;
    cursor: pointer;
    padding: 6px 4px;
}

.preview-checkbox {
    width: 18px;
    height: 18px;
    accent-color: var(--accent, #4f46e5);
    cursor: pointer;
}

.preview-input-line {
    height: 2px;
}

.preview-color-input {
    width: 48px;
    height: 36px;
    border: 1px solid #dadce0;
    border-radius: 6px;
    padding: 2px;
    cursor: pointer;
    margin-top: 8px;
}

/* SUBMISSIONS TAB */
.submissions-layout {
    flex: 1;
    overflow-y: auto;
    padding: 24px;
}

.no-submissions {
    text-align: center;
    color: #9ca3af;
    padding: 60px 0;
    font-size: 0.9rem;
}

.submissions-table {
    width: 100%;
    border-collapse: collapse;
    font-size: 0.875rem;
    background: #fff;
}

.submissions-table thead {
    background: #f3f4f6;
}

.submissions-table th {
    text-align: left;
    padding: 10px 12px;
    font-size: 0.75rem;
    font-weight: 600;
    color: #111827;
    border-bottom: 1px solid #e5e7eb;
    white-space: nowrap;
}

.submissions-table tbody tr {
    border-bottom: 1px solid #e5e7eb;
}

.submissions-table tbody tr:hover {
    background: #f9fafb;
}

.submissions-table td {
    padding: 10px 12px;
    font-size: 0.75rem;
    color: #6b7280;
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
    max-width: 200px;
}

.sub-member {
    display: flex;
    align-items: center;
    gap: 6px;
    font-size: 0.75rem;
}

.sub-member-avatar {
    width: 22px;
    height: 22px;
    border-radius: 50%;
    object-fit: cover;
    flex-shrink: 0;
}

.sub-member-avatar--initials {
    background: #e0e7ff;
    color: #4338ca;
    font-size: 0.7rem;
    font-weight: 600;
    display: flex;
    align-items: center;
    justify-content: center;
    text-transform: uppercase;
}

.sub-unknown {
    font-size: 0.8rem;
    color: #6b7280;
    font-family: monospace;
}

.sub-public-badge {
    display: inline-flex;
    align-items: center;
    gap: 4px;
    font-size: 0.8rem;
    color: #6b7280;
    background: #f3f4f6;
    border-radius: 12px;
    padding: 2px 10px 2px 8px;
}

.sub-public-badge svg {
    width: 13px;
    height: 13px;
    flex-shrink: 0;
}

/* MASTER LINK PICKER, matches FormLinkedPicker style */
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

/* SHARE MODAL */
.modal-overlay {
    position: fixed;
    inset: 0;
    background: rgba(0, 0, 0, 0.4);
    display: flex;
    align-items: center;
    justify-content: center;
    z-index: 100;
}

.share-modal {
    background: #fff;
    border-radius: 10px;
    padding: 28px;
    width: 480px;
    max-width: 90vw;
    box-shadow: 0 8px 32px rgba(0, 0, 0, 0.15);
}

.share-modal-title {
    font-size: 1.1rem;
    font-weight: 700;
    margin-bottom: 6px;
    color: #111;
}

.share-modal-desc {
    font-size: 0.875rem;
    color: #6b7280;
    margin-bottom: 16px;
}

.share-link-row {
    display: flex;
    gap: 8px;
    margin-bottom: 16px;
}

.share-link-input {
    flex: 1;
    border: 1px solid #e5e7eb;
    border-radius: 6px;
    padding: 8px 12px;
    font-size: 0.8rem;
    color: #374151;
    outline: none;
}

.btn-copy {
    padding: 8px 16px;
    background: #4f46e5;
    color: #fff;
    border: none;
    border-radius: 6px;
    cursor: pointer;
    font-size: 0.875rem;
    font-weight: 500;
}

.btn-close-modal {
    width: 100%;
    padding: 8px;
    background: none;
    border: 1px solid #e5e7eb;
    border-radius: 6px;
    cursor: pointer;
    font-size: 0.875rem;
    color: #6b7280;
}

.btn-close-modal:hover {
    background: #f9fafb;
}
</style>
