<!-- Copyright (c) 2022 Twigex, SIA. -->
<!-- SPDX-License-Identifier: AGPL-3.0-only -->
<template>
    <!-- App list (no appId) -->
    <div v-if="!route.params.appId" class="flex flex-col h-full">
        <div
            class="flex items-center justify-between px-6 py-4 border-b border-gray-200 bg-white flex-shrink-0"
        >
            <div class="flex items-center gap-2">
                <RectangleGroupIcon class="h-5 w-5 text-indigo-500" />
                <h1 class="text-base font-semibold text-gray-900">
                    {{ t("projects.app_builder.title") }}
                </h1>
            </div>
            <BaseButton
                v-if="rolesStore.hasPermission('create_app')"
                :prepend-icon="PlusIcon"
                @click="createApp"
            >
                {{ t("projects.app_builder.new_app") }}
            </BaseButton>
        </div>

        <!-- App cards grid -->
        <div class="flex-1 overflow-y-auto p-6">
            <div v-if="apps.length" class="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-3 gap-4">
                <div
                    v-for="app in apps"
                    :key="app.id"
                    class="bg-white border border-gray-200 rounded-lg p-4 hover:border-indigo-300 hover:shadow-sm transition-all relative group"
                >
                    <div
                        class="flex items-center gap-3 mb-2 cursor-pointer"
                        @click="
                            router.push({
                                name: 'app-builder',
                                params: { id: route.params.id, appId: app.id },
                            })
                        "
                    >
                        <div class="p-2 rounded-lg bg-indigo-50">
                            <RectangleGroupIcon class="h-5 w-5 text-indigo-500" />
                        </div>
                        <span class="text-sm font-semibold text-gray-900 truncate">{{
                            app.name
                        }}</span>
                    </div>
                    <p class="text-xs text-gray-400">
                        {{ app.sections.length }} {{ t("projects.app_builder.sections") }}
                    </p>
                    <button
                        v-if="rolesStore.hasPermission('delete_app')"
                        @click.stop="deleteApp(app.id)"
                        class="absolute top-2 right-2 p-1 rounded opacity-0 group-hover:opacity-100 hover:bg-red-50 text-gray-300 hover:text-red-500 transition-all"
                        :title="t('common.button.delete')"
                    >
                        <XMarkIcon class="h-4 w-4" />
                    </button>
                </div>
            </div>

            <div v-else class="flex flex-col items-center justify-center h-64 text-center">
                <div class="p-4 rounded-2xl bg-indigo-50 mb-4">
                    <RectangleGroupIcon class="h-10 w-10 text-indigo-400" />
                </div>
                <p class="text-sm font-medium text-gray-600">
                    {{ t("projects.app_builder.empty_title") }}
                </p>
                <p class="text-xs text-gray-400 mt-1 max-w-xs">
                    {{ t("projects.app_builder.description") }}
                </p>
                <BaseButton
                    v-if="rolesStore.hasPermission('create_app')"
                    class="mt-4"
                    :prepend-icon="PlusIcon"
                    @click="createApp"
                >
                    {{ t("projects.app_builder.new_app") }}
                </BaseButton>
            </div>
        </div>
    </div>

    <!-- Builder (appId present) -->
    <div v-else class="flex flex-col h-full bg-gray-50">
        <!-- Top bar -->
        <div
            class="flex items-center gap-3 px-4 py-2 bg-white border-b border-gray-200 flex-shrink-0"
        >
            <button
                @click="router.push({ name: 'app-builder', params: { id: route.params.id } })"
                class="p-1.5 rounded hover:bg-gray-100 text-gray-500"
            >
                <ArrowLeftIcon class="h-4 w-4" />
            </button>
            <input
                v-model="currentApp.name"
                class="flex-1 text-sm font-semibold text-gray-900 bg-transparent border-0 focus:outline-none focus:ring-2 focus:ring-inset focus:ring-indigo-600 rounded px-1 py-0.5 max-w-xs"
                :placeholder="t('projects.app_builder.app_name_placeholder')"
            />
            <!-- Copy public link -->
            <BaseButton
                v-if="currentApp.public_token"
                size="small"
                variant="secondary"
                class="ml-auto mr-1 whitespace-nowrap !px-3 !py-1.5 !text-xs"
                :prepend-icon="LinkIcon"
                :title="t('projects.app_builder.copy_link')"
                @click="copyPublicLink"
            >
                {{
                    linkCopied
                        ? t("projects.app_builder.link_copied")
                        : t("projects.app_builder.copy_link")
                }}
            </BaseButton>
            <!-- Save button -->
            <BaseButton
                size="small"
                class="mr-2 !px-3 !py-1.5 !text-xs"
                :is-disabled="savePending"
                @click="saveApp"
            >
                {{ savePending ? t("projects.form_view.action.saving") : t("common.button.save") }}
            </BaseButton>
            <!-- Tabs -->
            <div class="flex rounded-md border border-gray-200 overflow-hidden text-xs font-medium">
                <button
                    v-for="tab in tabs"
                    :key="tab.key"
                    @click="activeTab = tab.key"
                    :class="[
                        'px-3 py-1.5',
                        activeTab === tab.key
                            ? 'bg-indigo-600 text-white'
                            : 'text-gray-600 hover:bg-gray-50',
                    ]"
                >
                    {{ tab.label }}
                </button>
            </div>
        </div>

        <!-- Build tab -->
        <div v-if="activeTab === 'build'" class="flex flex-1 min-h-0">
            <!-- Left: available tables -->
            <div class="w-56 flex-shrink-0 bg-white border-r border-gray-200 flex flex-col">
                <div class="px-3 py-2 border-b border-gray-100">
                    <p class="text-xs font-semibold text-gray-500 uppercase tracking-wide">
                        {{ t("projects.app_builder.workspace_tables") }}
                    </p>
                </div>
                <div class="flex-1 overflow-y-auto py-1">
                    <div v-if="loadingTables" class="flex justify-center py-6">
                        <div
                            class="h-5 w-5 animate-spin rounded-full border-2 border-indigo-500 border-t-transparent"
                        />
                    </div>
                    <div v-for="group in sectionTableGroups" :key="group.name">
                        <!-- Workspace group header -->
                        <button
                            @click="toggleWorkspaceGroup(group.name)"
                            class="w-full flex items-center gap-1.5 px-3 py-1.5 text-xs font-semibold text-gray-500 uppercase tracking-wide hover:bg-gray-50 transition-colors"
                        >
                            <svg
                                class="h-3 w-3 flex-shrink-0 transition-transform"
                                :class="expandedWorkspaces.has(group.name) ? 'rotate-90' : ''"
                                fill="none"
                                viewBox="0 0 24 24"
                                stroke="currentColor"
                                stroke-width="2"
                                aria-hidden="true"
                            >
                                <path
                                    stroke-linecap="round"
                                    stroke-linejoin="round"
                                    d="m8.25 4.5 7.5 7.5-7.5 7.5"
                                />
                            </svg>
                            <span class="truncate">{{ group.name }}</span>
                        </button>
                        <!-- Tables in group -->
                        <button
                            v-for="table in group.tables"
                            v-show="expandedWorkspaces.has(group.name)"
                            :key="table.id"
                            @click="addSection(table)"
                            :disabled="isSectionAdded(table.id)"
                            :class="[
                                'w-full flex items-center gap-2 px-3 py-2 text-sm text-left transition-colors',
                                isSectionAdded(table.id)
                                    ? 'text-gray-300 cursor-default'
                                    : 'text-gray-700 hover:bg-indigo-50 hover:text-indigo-700 cursor-pointer',
                            ]"
                        >
                            <TableCellsIcon
                                class="h-4 w-4 flex-shrink-0 ml-3"
                                :class="
                                    isSectionAdded(table.id) ? 'text-gray-200' : 'text-indigo-400'
                                "
                            />
                            <span class="truncate">{{ table.displayName || table.name }}</span>
                            <CheckIcon
                                v-if="isSectionAdded(table.id)"
                                class="h-3.5 w-3.5 ml-auto text-indigo-400 flex-shrink-0"
                            />
                            <PlusIcon v-else class="h-3.5 w-3.5 ml-auto flex-shrink-0" />
                        </button>
                    </div>
                    <p
                        v-if="!loadingTables && !sectionTableGroups.length"
                        class="text-xs text-gray-400 px-3 py-4 text-center"
                    >
                        {{ t("projects.app_builder.no_tables") }}
                    </p>
                </div>
            </div>

            <!-- Right: section cards -->
            <div class="flex-1 overflow-y-auto p-4">
                <draggable
                    v-if="currentApp.sections.length"
                    :list="currentApp.sections"
                    item-key="id"
                    handle=".drag-handle"
                    class="flex flex-col gap-3 max-w-2xl"
                >
                    <template #item="{ element: section, index: idx }">
                        <SectionCard
                            :section="section"
                            :appWorkspaceId="route.params.id"
                            :canMoveUp="idx > 0"
                            :canMoveDown="idx < currentApp.sections.length - 1"
                            :allSections="currentApp.sections"
                            @remove="removeSection"
                            @type-change="changeSectionType"
                            @perm-change="changeSectionPermLevel"
                            @toggle-field="toggleField"
                            @update-field="updateField"
                            @move="moveSection"
                            @apply-view="(sid, order) => applyView(sid, order)"
                            @name-fill-change="onNameFillChange"
                            @agg-rule-change="onAggRuleChange"
                            @fetch-from-change="onFetchFromChange"
                            @auto-number-change="onAutoNumberChange"
                            @display-mode-change="onDisplayModeChange"
                            @table-column-change="onTableColumnChange"
                            :expand-field-request="fieldExpandRequest[section.id]"
                            :show-name-fill-error="!!nameFillErrors[section.id]"
                            @name-fill-error-clear="delete nameFillErrors[$event]"
                        />
                    </template>
                </draggable>
                <div
                    v-else
                    class="flex flex-col items-center justify-center h-64 text-center text-sm text-gray-400"
                >
                    <ArrowLeftIcon class="h-8 w-8 mb-3 text-gray-200" />
                    <p>{{ t("projects.app_builder.add_section_hint") }}</p>
                </div>
            </div>
        </div>

        <!-- Preview tab -->
        <div v-else-if="activeTab === 'preview'" class="flex-1 overflow-y-auto p-6">
            <div class="max-w-2xl mx-auto bg-white rounded-xl shadow-sm border border-gray-200">
                <div class="bg-indigo-600 px-6 py-3 text-center">
                    <h2 class="text-xl font-bold text-white">
                        {{ currentApp.name || t("projects.app_builder.app_name_placeholder") }}
                    </h2>
                </div>
                <div class="p-6 flex flex-col gap-6">
                    <div
                        v-if="!visibleSections.length"
                        class="text-center text-sm text-gray-400 py-8"
                    >
                        {{ t("projects.app_builder.preview_empty") }}
                    </div>

                    <div
                        v-for="section in visibleSections"
                        :key="section.id"
                        class="border border-gray-200 rounded-lg"
                        style="position: relative"
                    >
                        <div
                            class="px-4 py-2.5 border-b border-gray-100 flex items-center gap-2 bg-gray-50"
                        >
                            <span
                                class="inline-flex px-2 py-0.5 rounded text-xs font-medium"
                                :class="{
                                    'bg-indigo-100 text-indigo-700': section.sectionType === 'form',
                                    'bg-amber-100 text-amber-700':
                                        section.sectionType === 'repeating',
                                    'bg-gray-100 text-gray-600': section.sectionType === 'list',
                                }"
                                >{{
                                    t("projects.app_builder.section_type." + section.sectionType)
                                }}</span
                            >
                            <span class="text-sm font-semibold text-gray-700">{{
                                section.tableName
                            }}</span>
                        </div>

                        <!-- List section -->
                        <div v-if="section.sectionType === 'list'" class="overflow-x-auto">
                            <div
                                v-if="!previewListData[section.id]"
                                class="px-4 py-3 text-xs text-gray-400"
                            >
                                {{ t("projects.form_view.loading") }}
                            </div>
                            <div
                                v-else-if="!previewListData[section.id].rows?.length"
                                class="px-4 py-3 text-xs text-gray-400 italic"
                            >
                                {{ t("projects.app_builder.list_empty") }}
                            </div>
                            <table v-else class="w-full text-sm">
                                <thead class="bg-gray-50 border-b border-gray-100">
                                    <tr>
                                        <th
                                            v-for="col in previewListData[section.id].columns"
                                            :key="col.key"
                                            class="px-4 py-2 text-left text-xs font-medium text-gray-500"
                                        >
                                            {{ col.label || col.key }}
                                        </th>
                                    </tr>
                                </thead>
                                <tbody class="divide-y divide-gray-50">
                                    <tr
                                        v-for="row in previewListData[section.id].rows"
                                        :key="row.id"
                                        class="hover:bg-gray-50"
                                    >
                                        <td
                                            v-for="col in previewListData[section.id].columns"
                                            :key="col.key"
                                            class="px-4 py-2 text-gray-700 text-xs"
                                        >
                                            {{ row[col.key] ?? "" }}
                                        </td>
                                    </tr>
                                </tbody>
                            </table>
                        </div>

                        <!-- TABLE MODE for repeating sections -->
                        <template
                            v-if="
                                section.sectionType === 'repeating' &&
                                section.displayMode === 'table'
                            "
                        >
                            <div class="overflow-x-auto p-4">
                                <table class="rep-table" :data-section-id="section.id">
                                    <thead>
                                        <tr>
                                            <th
                                                v-for="field in tableColumns(section)"
                                                :key="field.headerId"
                                                :data-column-name="field.name"
                                                :style="
                                                    field.columnWidthPx
                                                        ? {
                                                              width: field.columnWidthPx + 'px',
                                                              minWidth: field.columnWidthPx + 'px',
                                                          }
                                                        : null
                                                "
                                            >
                                                {{ field.label || field.name
                                                }}<span
                                                    v-if="field.required"
                                                    class="text-red-400 ml-0.5"
                                                    >*</span
                                                >
                                                <button
                                                    type="button"
                                                    class="rep-th-resize-handle"
                                                    @mousedown="
                                                        startResize(
                                                            section.id,
                                                            field,
                                                            tableColumnWidth(field),
                                                            $event,
                                                        )
                                                    "
                                                    :title="t('projects.app_builder.resize_column')"
                                                >
                                                    <span class="rep-th-resize-bar" />
                                                </button>
                                            </th>
                                            <th class="rep-table-action-th"></th>
                                        </tr>
                                    </thead>
                                    <tbody
                                        v-for="(row, rowIdx) in previewData[section.id]"
                                        :key="rowIdx"
                                    >
                                        <tr>
                                            <td
                                                v-for="field in tableColumns(section)"
                                                :key="field.headerId"
                                                :data-column-name="field.name"
                                                :style="
                                                    field.columnWidthPx
                                                        ? {
                                                              width: field.columnWidthPx + 'px',
                                                              minWidth: field.columnWidthPx + 'px',
                                                          }
                                                        : null
                                                "
                                            >
                                                <AppSectionFieldInput
                                                    v-if="previewFieldVisible(field, row)"
                                                    :type="previewFieldType(field)"
                                                    :field="field"
                                                    :isAutoNumber="
                                                        section.autoNumberEnabled &&
                                                        field.name === section.autoNumberField
                                                    "
                                                    :autoNumberPlaceholder="
                                                        formatAutoNumberPreview(
                                                            section.autoNumberPrefix,
                                                            section.autoNumberPadding,
                                                        )
                                                    "
                                                    :linkedId="linkedPickerTableId(field)"
                                                    :token="currentApp.public_token"
                                                    :members="previewMembers"
                                                    variant="cell"
                                                    inTable
                                                    :modelValue="
                                                        previewData[section.id][rowIdx][field.name]
                                                    "
                                                    @update:modelValue="
                                                        onPreviewFieldInput(
                                                            section,
                                                            rowIdx,
                                                            field,
                                                            $event,
                                                        )
                                                    "
                                                />
                                            </td>
                                            <td class="rep-table-action-td">
                                                <button
                                                    type="button"
                                                    @click="removePreviewRow(section.id, rowIdx)"
                                                    class="rep-remove-btn"
                                                    :title="t('projects.app_builder.remove_row')"
                                                >
                                                    ×
                                                </button>
                                            </td>
                                        </tr>
                                        <!-- always-visible detail row for non-column fields -->
                                        <tr
                                            v-if="
                                                section.fields.some(
                                                    (f) =>
                                                        f.visible &&
                                                        !SYSTEM_FIELDS.includes(f.name) &&
                                                        f.tableColumn === false,
                                                )
                                            "
                                            class="rep-detail-row"
                                        >
                                            <td
                                                :colspan="
                                                    section.fields.filter(
                                                        (f) =>
                                                            f.visible &&
                                                            !SYSTEM_FIELDS.includes(f.name) &&
                                                            f.tableColumn !== false,
                                                    ).length + 1
                                                "
                                            >
                                                <div class="p-4 grid grid-cols-2 gap-3">
                                                    <div
                                                        v-for="field in section.fields.filter(
                                                            (f) =>
                                                                f.visible &&
                                                                !SYSTEM_FIELDS.includes(f.name) &&
                                                                f.tableColumn === false &&
                                                                previewFieldVisible(f, row),
                                                        )"
                                                        :key="field.headerId"
                                                        :class="
                                                            field.columnWidth === 'full'
                                                                ? 'col-span-2'
                                                                : 'col-span-1'
                                                        "
                                                    >
                                                        <label
                                                            class="block text-xs font-medium text-gray-600 mb-1"
                                                            >{{ field.label || field.name }}</label
                                                        >
                                                        <AppSectionFieldInput
                                                            :type="previewFieldType(field)"
                                                            :field="field"
                                                            :isAutoNumber="
                                                                section.autoNumberEnabled &&
                                                                field.name ===
                                                                    section.autoNumberField
                                                            "
                                                            :autoNumberPlaceholder="
                                                                formatAutoNumberPreview(
                                                                    section.autoNumberPrefix,
                                                                    section.autoNumberPadding,
                                                                )
                                                            "
                                                            :linkedId="linkedPickerTableId(field)"
                                                            :token="currentApp.public_token"
                                                            :members="previewMembers"
                                                            variant="block"
                                                            inTable
                                                            :modelValue="
                                                                previewData[section.id][rowIdx][
                                                                    field.name
                                                                ]
                                                            "
                                                            @update:modelValue="
                                                                onPreviewFieldInput(
                                                                    section,
                                                                    rowIdx,
                                                                    field,
                                                                    $event,
                                                                )
                                                            "
                                                        />
                                                    </div>
                                                </div>
                                            </td>
                                        </tr>
                                    </tbody>
                                </table>
                            </div>
                            <div class="px-4 pb-4 flex flex-col gap-2">
                                <button
                                    type="button"
                                    class="text-xs text-indigo-500 border border-dashed border-indigo-200 rounded px-3 py-1.5 w-full hover:bg-indigo-50"
                                    @click="addPreviewRow(section.id, section)"
                                >
                                    + {{ t("projects.app_builder.add_row") }}
                                </button>
                                <template v-if="previewSectionTotals(section)">
                                    <div class="totals-footer">
                                        <div
                                            v-for="f in previewSectionTotals(section).fields"
                                            :key="f.name"
                                            class="totals-row"
                                        >
                                            <span class="totals-label">{{
                                                f.label || f.name
                                            }}</span>
                                            <span class="totals-value">{{
                                                Number(
                                                    previewSectionTotals(section).totals[f.name],
                                                ).toFixed(2)
                                            }}</span>
                                        </div>
                                    </div>
                                </template>
                            </div>
                        </template>

                        <!-- VERTICAL MODE (default) -->
                        <template v-else>
                            <div
                                v-for="(row, rowIdx) in section.sectionType !== 'list'
                                    ? previewData[section.id]
                                    : []"
                                :key="rowIdx"
                            >
                                <div
                                    v-if="rowIdx > 0 && section.sectionType === 'repeating'"
                                    class="flex items-center gap-2 px-4 pt-3"
                                >
                                    <div class="flex-1 border-t border-dashed border-gray-200" />
                                    <button
                                        type="button"
                                        class="text-xs text-gray-400 hover:text-red-500"
                                        @click="removePreviewRow(section.id, rowIdx)"
                                    >
                                        {{ t("projects.app_builder.remove_row") }}
                                    </button>
                                </div>
                                <div class="p-4 grid grid-cols-2 gap-3">
                                    <div
                                        v-for="field in section.fields.filter(
                                            (f) =>
                                                f.visible &&
                                                !SYSTEM_FIELDS.includes(f.name) &&
                                                previewFieldVisible(f, row),
                                        )"
                                        :key="field.headerId"
                                        :class="
                                            field.columnWidth === 'full'
                                                ? 'col-span-2'
                                                : 'col-span-1'
                                        "
                                    >
                                        <label class="block text-xs font-medium text-gray-600 mb-1">
                                            {{ field.label || field.name }}
                                            <span v-if="field.required" class="text-red-400 ml-0.5"
                                                >*</span
                                            >
                                        </label>

                                        <AppSectionFieldInput
                                            :type="previewFieldType(field)"
                                            :field="field"
                                            :isAutoNumber="
                                                section.autoNumberEnabled &&
                                                field.name === section.autoNumberField
                                            "
                                            :autoNumberPlaceholder="
                                                formatAutoNumberPreview(
                                                    section.autoNumberPrefix,
                                                    section.autoNumberPadding,
                                                )
                                            "
                                            :linkedId="linkedPickerTableId(field)"
                                            :token="currentApp.public_token"
                                            :tables="availableTables"
                                            :members="previewMembers"
                                            variant="block"
                                            :modelValue="
                                                previewData[section.id][rowIdx][field.name]
                                            "
                                            @update:modelValue="
                                                onPreviewFieldInput(section, rowIdx, field, $event)
                                            "
                                        />
                                    </div>
                                </div>
                            </div>

                            <div
                                v-if="section.sectionType === 'repeating'"
                                class="px-4 pb-4 flex flex-col gap-2"
                            >
                                <button
                                    type="button"
                                    class="text-xs text-indigo-500 border border-dashed border-indigo-200 rounded px-3 py-1.5 w-full hover:bg-indigo-50"
                                    @click="addPreviewRow(section.id, section)"
                                >
                                    + {{ t("projects.app_builder.add_row") }}
                                </button>
                                <template v-if="previewSectionTotals(section)">
                                    <div class="totals-footer">
                                        <div
                                            v-for="f in previewSectionTotals(section).fields"
                                            :key="f.name"
                                            class="totals-row"
                                        >
                                            <span class="totals-label">{{
                                                f.label || f.name
                                            }}</span>
                                            <span class="totals-value">{{
                                                Number(
                                                    previewSectionTotals(section).totals[f.name],
                                                ).toFixed(2)
                                            }}</span>
                                        </div>
                                    </div>
                                </template>
                            </div> </template
                        ><!-- end vertical mode -->
                    </div>

                    <div v-if="previewAggregatedTotals.length" class="invoice-totals-summary">
                        <div
                            v-for="(item, idx) in previewAggregatedTotals"
                            :key="item.label"
                            class="invoice-totals-row"
                            :class="{
                                'invoice-totals-row--total':
                                    idx === previewAggregatedTotals.length - 1,
                            }"
                        >
                            <span class="invoice-totals-label">{{ item.label }}</span>
                            <span class="invoice-totals-value">{{ item.value.toFixed(2) }}</span>
                        </div>
                    </div>

                    <div v-if="visibleSections.length" class="pt-2">
                        <button
                            disabled
                            class="w-full rounded-md bg-indigo-600 opacity-60 py-2 text-sm font-medium text-white cursor-default"
                        >
                            {{ t("projects.app_builder.submit") }}
                        </button>
                    </div>
                </div>
            </div>
        </div>

        <!-- Submissions tab -->
        <div v-else-if="activeTab === 'submissions'" class="sub-layout">
            <!-- Toolbar: date filter + export -->
            <div class="flex flex-wrap items-center gap-2 py-3 border-b border-gray-100">
                <div class="relative">
                    <div
                        v-if="dateFromOpen"
                        class="fixed inset-0 z-40"
                        @click="dateFromOpen = false"
                    />
                    <button
                        type="button"
                        @click="dateFromOpen = !dateFromOpen"
                        class="rounded-md border border-gray-200 px-2 py-1 text-xs hover:bg-gray-50 focus:outline-none focus:ring-2 focus:ring-inset focus:ring-indigo-600 min-w-[110px] text-left"
                        :class="sessionDateFrom ? 'text-gray-700' : 'text-gray-400'"
                    >
                        {{ sessionDateFrom || t("projects.form_view.placeholder.pick_date") }}
                    </button>
                    <div
                        v-if="dateFromOpen"
                        class="absolute top-full left-0 mt-1 z-50 bg-white rounded-lg shadow-lg border border-gray-100"
                        style="width: max-content"
                    >
                        <DatePicker
                            v-model="sessionDateFrom"
                            @update:modelValue="dateFromOpen = false"
                        />
                    </div>
                </div>
                <span class="text-xs text-gray-400">–</span>
                <div class="relative">
                    <div v-if="dateToOpen" class="fixed inset-0 z-40" @click="dateToOpen = false" />
                    <button
                        type="button"
                        @click="dateToOpen = !dateToOpen"
                        class="rounded-md border border-gray-200 px-2 py-1 text-xs hover:bg-gray-50 focus:outline-none focus:ring-2 focus:ring-inset focus:ring-indigo-600 min-w-[110px] text-left"
                        :class="sessionDateTo ? 'text-gray-700' : 'text-gray-400'"
                    >
                        {{ sessionDateTo || t("projects.form_view.placeholder.pick_date") }}
                    </button>
                    <div
                        v-if="dateToOpen"
                        class="absolute top-full left-0 mt-1 z-50 bg-white rounded-lg shadow-lg border border-gray-100"
                        style="width: max-content"
                    >
                        <DatePicker
                            v-model="sessionDateTo"
                            @update:modelValue="dateToOpen = false"
                        />
                    </div>
                </div>
                <BaseButton size="small" @click="applySessionFilter">
                    {{ t("common.button.filter") }}
                </BaseButton>
                <BaseButton size="small" variant="secondary" @click="clearSessionFilter">
                    {{ t("common.button.clear") }}
                </BaseButton>
                <BaseButton
                    size="small"
                    variant="secondary"
                    class="ml-auto"
                    @click="exportSessionsCSV"
                >
                    {{ t("projects.app_builder.submissions.export_csv") }}
                </BaseButton>
            </div>
            <div v-if="sessionsLoading" class="flex justify-center py-12">
                <div
                    class="h-6 w-6 animate-spin rounded-full border-2 border-indigo-500 border-t-transparent"
                />
            </div>
            <div v-else-if="!sessions.length" class="sub-empty">
                <InboxIcon class="h-10 w-10 mx-auto mb-3 text-gray-200" />
                <p>{{ t("projects.app_builder.submissions_empty") }}</p>
            </div>
            <table v-else class="sub-table">
                <thead>
                    <tr>
                        <th>{{ t("projects.form_view.submissions.id") }}</th>
                        <th>{{ t("projects.form_view.submissions.submitted_by") }}</th>
                        <th>{{ t("projects.form_view.submissions.date") }}</th>
                        <th></th>
                    </tr>
                </thead>
                <tbody v-for="session in sessions" :key="session.id">
                    <tr
                        class="cursor-pointer transition-colors"
                        @click="toggleSessionDetail(session.id)"
                    >
                        <td>#{{ session.id.slice(0, 8) }}</td>
                        <td>
                            <SubmitterBadge
                                :submitterInfo="session.submitter_info"
                                :submittedBy="session.submitted_by"
                            />
                        </td>
                        <td>{{ dateOps.getDateAndTime(session.submitted_at) }}</td>
                        <td class="text-gray-400 sub-chevron-cell">
                            <ChevronDownIcon
                                v-if="expandedSession === session.id"
                                class="h-4 w-4"
                            />
                            <ChevronRightIcon v-else class="h-4 w-4" />
                        </td>
                    </tr>
                    <!-- Expanded detail row -->
                    <tr v-if="expandedSession === session.id" class="sub-expanded-row">
                        <td colspan="4" class="sub-detail-cell">
                            <div v-if="sessionDetailLoading" class="text-xs text-gray-400 py-2">
                                {{ t("projects.form_view.loading") }}
                            </div>
                            <div
                                v-else-if="sessionDetail"
                                class="flex flex-col divide-y divide-gray-200"
                            >
                                <div
                                    v-for="sec in sessionDetail.sections"
                                    :key="sec.section_id"
                                    class="py-3 first:pt-0 last:pb-0"
                                >
                                    <!-- Section header -->
                                    <div class="flex items-center gap-2 mb-2">
                                        <span
                                            class="inline-flex items-center rounded px-1.5 py-0.5 text-xs font-medium"
                                            :class="
                                                sec.section_type === 'list'
                                                    ? 'bg-indigo-50 text-indigo-600'
                                                    : sec.section_type === 'repeating'
                                                      ? 'bg-amber-50 text-amber-600'
                                                      : 'bg-gray-100 text-gray-600'
                                            "
                                        >
                                            {{
                                                sec.section_type === "list"
                                                    ? t("projects.app_builder.section_type.list")
                                                    : sec.section_type === "repeating"
                                                      ? t(
                                                            "projects.app_builder.section_type.repeating",
                                                        )
                                                      : t("projects.app_builder.section_type.form")
                                            }}
                                        </span>
                                        <span class="text-xs font-medium text-gray-700">{{
                                            sec.section_name
                                        }}</span>
                                    </div>
                                    <!-- Form section: render as a 2-column card grid -->
                                    <div
                                        v-if="sec.section_type === 'form' && sec.tasks?.length"
                                        class="inv-header-grid"
                                    >
                                        <div
                                            v-for="h in sec.headers.filter((h) => h.visible)"
                                            :key="h.header_name"
                                            class="inv-field"
                                        >
                                            <span class="inv-field-label">{{
                                                h.label || h.header_name
                                            }}</span>
                                            <span
                                                v-if="sec.tasks[0][h.header_name]?.color"
                                                class="inv-field-value inline-flex items-center px-1.5 py-0.5 text-white text-xs rounded-full"
                                                :style="{
                                                    backgroundColor:
                                                        sec.tasks[0][h.header_name].color,
                                                }"
                                            >
                                                {{ sec.tasks[0][h.header_name].name }}
                                            </span>
                                            <UserAvatarWithText
                                                v-else-if="h.field_type === 'assignee'"
                                                class="inv-field-value gap-1.5"
                                                :user-id="sec.tasks[0][h.header_name]?.id"
                                                avatar-class="h-5 w-5 shrink-0"
                                                text-class="text-xs text-gray-700"
                                            />
                                            <span
                                                v-else-if="sec.tasks[0][h.header_name]?.id"
                                                class="inv-field-value inline-flex items-center px-1.5 py-0.5 text-xs rounded-full cursor-pointer bg-indigo-50 text-indigo-700 hover:bg-indigo-100"
                                                @click="
                                                    openLinkedTask(
                                                        sec.tasks[0][h.header_name],
                                                        h.parent_table_id || h.linked_id,
                                                    )
                                                "
                                            >
                                                <span class="mx-1">{{
                                                    sec.tasks[0][h.header_name].name
                                                }}</span>
                                            </span>
                                            <span
                                                v-else-if="
                                                    (h.linked_id || h.parent_table_id) &&
                                                    sec.tasks[0][h.header_name]
                                                "
                                                class="inv-field-value inline-flex items-center px-1.5 py-0.5 text-xs rounded-full bg-indigo-50 text-indigo-700"
                                            >
                                                <span class="mx-1">{{
                                                    sec.tasks[0][h.header_name]
                                                }}</span>
                                            </span>
                                            <span
                                                v-else-if="
                                                    h.field_type === 'date' ||
                                                    h.field_type === 'default_date'
                                                "
                                                class="inv-field-value"
                                                >{{
                                                    formatDetailDate(sec.tasks[0][h.header_name])
                                                }}</span
                                            >
                                            <span v-else class="inv-field-value">{{
                                                formatDetailCell(sec.tasks[0][h.header_name]) || "—"
                                            }}</span>
                                        </div>
                                    </div>
                                    <!-- Repeating / List section: table with optional totals footer -->
                                    <div
                                        v-if="sec.section_type !== 'form' && sec.tasks?.length"
                                        class="overflow-x-auto rounded border border-gray-200"
                                    >
                                        <table class="w-full text-xs">
                                            <thead class="bg-white border-b border-gray-100">
                                                <tr>
                                                    <th
                                                        v-for="h in sec.headers.filter(
                                                            (h) => h.visible,
                                                        )"
                                                        :key="h.header_name"
                                                        class="px-3 py-1.5 font-medium text-gray-500 whitespace-nowrap"
                                                        :class="
                                                            [
                                                                'decimal',
                                                                'number',
                                                                'calculations',
                                                            ].includes(h.field_type)
                                                                ? 'text-right'
                                                                : 'text-left'
                                                        "
                                                    >
                                                        {{ h.label || h.header_name }}
                                                    </th>
                                                </tr>
                                            </thead>
                                            <tbody class="divide-y divide-gray-100">
                                                <tr
                                                    v-for="(task, ti) in sec.tasks"
                                                    :key="ti"
                                                    class="hover:bg-gray-50"
                                                >
                                                    <td
                                                        v-for="h in sec.headers.filter(
                                                            (h) => h.visible,
                                                        )"
                                                        :key="h.header_name"
                                                        class="px-3 py-1.5 whitespace-nowrap"
                                                        :class="
                                                            [
                                                                'decimal',
                                                                'number',
                                                                'calculations',
                                                            ].includes(h.field_type)
                                                                ? 'text-right'
                                                                : 'text-left'
                                                        "
                                                    >
                                                        <span
                                                            v-if="task[h.header_name]?.color"
                                                            class="inline-flex items-center px-1.5 py-0.5 text-white text-xs rounded-full shadow"
                                                            :style="{
                                                                backgroundColor:
                                                                    task[h.header_name].color,
                                                            }"
                                                        >
                                                            <span style="font-size: 12px">{{
                                                                task[h.header_name].name
                                                            }}</span>
                                                        </span>
                                                        <span
                                                            v-else-if="
                                                                h.field_type === 'file' &&
                                                                Array.isArray(task[h.header_name])
                                                            "
                                                            class="flex flex-wrap gap-1"
                                                        >
                                                            <button
                                                                v-for="f in task[h.header_name]"
                                                                :key="f.id"
                                                                type="button"
                                                                :title="getFileName(f)"
                                                                style="
                                                                    width: 24px;
                                                                    height: 20px;
                                                                    background: #f3f4f6;
                                                                    border-radius: 4px;
                                                                    border: 1px solid #d1d5db;
                                                                    display: flex;
                                                                    align-items: center;
                                                                    justify-content: center;
                                                                    cursor: pointer;
                                                                    padding: 0;
                                                                "
                                                                @click="
                                                                    openSubmissionFile(
                                                                        f,
                                                                        task[h.header_name],
                                                                    )
                                                                "
                                                            >
                                                                <div
                                                                    :class="fileTypeOf(f).color"
                                                                    style="display: flex"
                                                                >
                                                                    <component
                                                                        :is="fileTypeOf(f).icon"
                                                                        class="h-3 w-3"
                                                                    />
                                                                </div>
                                                            </button>
                                                        </span>
                                                        <span
                                                            v-else-if="
                                                                Array.isArray(task[h.header_name])
                                                            "
                                                            class="inline-flex flex-wrap gap-1"
                                                        >
                                                            <span
                                                                v-for="item in task[h.header_name]"
                                                                :key="item.id || item"
                                                                :class="[
                                                                    'inline-flex items-center px-1.5 py-0.5 text-xs rounded-full shadow',
                                                                    h.linked_id && item.id
                                                                        ? 'bg-indigo-50 text-indigo-700 cursor-pointer hover:bg-indigo-100'
                                                                        : 'bg-gray-100 text-gray-600',
                                                                ]"
                                                                @click.stop="
                                                                    h.linked_id && item.id
                                                                        ? openLinkedTask(
                                                                              item,
                                                                              h.linked_id,
                                                                          )
                                                                        : null
                                                                "
                                                            >
                                                                <span class="mx-1">{{
                                                                    item.name || item
                                                                }}</span>
                                                            </span>
                                                        </span>
                                                        <UserAvatarWithText
                                                            v-else-if="h.field_type === 'assignee'"
                                                            class="gap-1.5"
                                                            :user-id="task[h.header_name]?.id"
                                                            avatar-class="h-5 w-5 shrink-0"
                                                            text-class="text-xs text-gray-700"
                                                        />
                                                        <span
                                                            v-else-if="task[h.header_name]?.id"
                                                            class="inline-flex items-center px-1.5 py-0.5 text-xs rounded-full shadow cursor-pointer bg-indigo-50 text-indigo-700 hover:bg-indigo-100"
                                                            @click.stop="
                                                                openLinkedTask(
                                                                    task[h.header_name],
                                                                    h.parent_table_id ||
                                                                        h.linked_id,
                                                                )
                                                            "
                                                        >
                                                            <span class="mx-1">{{
                                                                task[h.header_name].name
                                                            }}</span>
                                                        </span>
                                                        <span
                                                            v-else-if="
                                                                (h.linked_id ||
                                                                    h.parent_table_id) &&
                                                                task[h.header_name]
                                                            "
                                                            class="inline-flex items-center px-1.5 py-0.5 text-xs rounded-full shadow bg-indigo-50 text-indigo-700"
                                                        >
                                                            <span class="mx-1">{{
                                                                task[h.header_name]
                                                            }}</span>
                                                        </span>
                                                        <span
                                                            v-else-if="
                                                                h.field_type === 'date' ||
                                                                h.field_type === 'default_date'
                                                            "
                                                            class="text-gray-700"
                                                            >{{
                                                                formatDetailDate(
                                                                    task[h.header_name],
                                                                )
                                                            }}</span
                                                        >
                                                        <span
                                                            v-else-if="
                                                                [
                                                                    'decimal',
                                                                    'number',
                                                                    'calculations',
                                                                ].includes(h.field_type) &&
                                                                task[h.header_name] !== '' &&
                                                                task[h.header_name] !== null &&
                                                                task[h.header_name] !== undefined
                                                            "
                                                            class="text-gray-700 tabular-nums"
                                                            >{{
                                                                Number(task[h.header_name]).toFixed(
                                                                    2,
                                                                )
                                                            }}</span
                                                        >
                                                        <span v-else class="text-gray-700">{{
                                                            formatDetailCell(task[h.header_name])
                                                        }}</span>
                                                    </td>
                                                </tr>
                                            </tbody>
                                            <tfoot
                                                v-if="secNumericTotals(sec)"
                                                class="border-t-2 border-gray-300 bg-gray-50"
                                            >
                                                <tr>
                                                    <td
                                                        v-for="h in sec.headers.filter(
                                                            (h) => h.visible,
                                                        )"
                                                        :key="h.header_name"
                                                        class="px-3 py-1.5 text-xs whitespace-nowrap font-semibold text-gray-900"
                                                        :class="
                                                            [
                                                                'decimal',
                                                                'number',
                                                                'calculations',
                                                            ].includes(h.field_type)
                                                                ? 'text-right'
                                                                : 'text-left'
                                                        "
                                                    >
                                                        {{
                                                            secNumericTotals(sec)[h.header_name] !=
                                                            null
                                                                ? Number(
                                                                      secNumericTotals(sec)[
                                                                          h.header_name
                                                                      ],
                                                                  ).toFixed(2)
                                                                : ""
                                                        }}
                                                    </td>
                                                </tr>
                                            </tfoot>
                                        </table>
                                    </div>
                                    <div
                                        v-if="!sec.tasks?.length && sec.section_type !== 'form'"
                                        class="text-xs text-gray-400 italic mt-1"
                                    >
                                        {{ t("projects.app_builder.list_empty") }}
                                    </div>
                                </div>
                                <!-- Aggregated totals at the bottom, after all sections -->
                                <div v-if="sessionDetailTotals.length" class="inv-totals-card mt-2">
                                    <div
                                        v-for="(item, idx) in sessionDetailTotals"
                                        :key="item.label"
                                        class="inv-totals-row"
                                        :class="{
                                            'inv-totals-row--grand':
                                                idx === sessionDetailTotals.length - 1,
                                        }"
                                    >
                                        <span class="inv-totals-label">{{ item.label }}</span>
                                        <span class="inv-totals-value">{{
                                            item.value.toFixed(2)
                                        }}</span>
                                    </div>
                                </div>
                            </div>
                        </td>
                    </tr>
                </tbody>
            </table>
            <!-- Pagination -->
            <div
                v-if="sessionsTotal > 0"
                class="flex items-center justify-between py-3 border-t border-gray-100 text-xs text-gray-500"
            >
                <BaseButton
                    size="small"
                    variant="secondary"
                    :is-disabled="sessionOffset === 0"
                    @click="prevSessionPage"
                >
                    ← {{ t("common.button.previous") }}
                </BaseButton>
                <span>{{
                    t("projects.app_builder.submissions.showing", {
                        from: sessionOffset + 1,
                        to: Math.min(sessionOffset + sessionLimit, sessionsTotal),
                        total: sessionsTotal,
                    })
                }}</span>
                <BaseButton
                    size="small"
                    variant="secondary"
                    :is-disabled="sessionOffset + sessionLimit >= sessionsTotal"
                    @click="nextSessionPage"
                >
                    {{ t("common.button.next") }} →
                </BaseButton>
            </div>
        </div>

        <!-- Access tab -->
        <div v-else-if="activeTab === 'access'" class="flex-1 overflow-y-auto p-6">
            <div class="max-w-lg flex flex-col gap-5">
                <!-- Add member -->
                <div>
                    <p class="text-xs font-medium text-gray-600 mb-2">
                        {{ t("projects.app_builder.access.add_member") }}
                    </p>
                    <div class="flex gap-2">
                        <input
                            v-model="memberSearch"
                            @input="searchWorkspaceMembers"
                            class="flex-1 rounded-md border border-gray-300 px-3 py-1.5 text-sm text-gray-900 focus:outline-none focus:ring-2 focus:ring-inset focus:ring-indigo-600"
                            :placeholder="t('projects.app_builder.access.search_placeholder')"
                        />
                    </div>
                    <!-- Search results -->
                    <div
                        v-if="memberSearchResults.length"
                        class="mt-1 border border-gray-200 rounded-md overflow-hidden shadow-sm"
                    >
                        <button
                            v-for="u in memberSearchResults"
                            :key="u.id"
                            @click="addMember(u)"
                            class="w-full flex items-center gap-2 px-3 py-2 text-sm text-left hover:bg-indigo-50 transition-colors"
                        >
                            <div
                                class="h-6 w-6 rounded-full bg-indigo-100 flex items-center justify-center text-xs font-semibold text-indigo-600 flex-shrink-0"
                            >
                                {{ (u.name?.[0] || "") + (u.lastname?.[0] || "") }}
                            </div>
                            <span class="text-gray-800">{{ u.name }} {{ u.lastname }}</span>
                            <span class="ml-auto text-xs text-gray-400">{{ u.email }}</span>
                        </button>
                    </div>
                </div>

                <!-- Member list -->
                <div v-if="appMembers.length">
                    <p class="text-xs font-medium text-gray-600 mb-2">
                        {{ t("projects.app_builder.access.members") }}
                    </p>
                    <div
                        class="border border-gray-200 rounded-md overflow-hidden divide-y divide-gray-100"
                    >
                        <div
                            v-for="m in appMembers"
                            :key="m.user_id"
                            class="flex items-center gap-3 px-3 py-2.5"
                        >
                            <div
                                class="h-7 w-7 rounded-full bg-indigo-100 flex items-center justify-center text-xs font-semibold text-indigo-600 flex-shrink-0"
                            >
                                {{ (m.name?.[0] || "") + (m.lastname?.[0] || "") }}
                            </div>
                            <span class="text-sm text-gray-800 flex-1 truncate"
                                >{{ m.name }} {{ m.lastname }}</span
                            >
                            <template v-if="m.user_id === currentApp.created_by">
                                <span
                                    class="text-xs font-medium text-indigo-600 bg-indigo-50 px-2 py-0.5 rounded"
                                    >{{ t("projects.app_builder.access.owner") }}</span
                                >
                            </template>
                            <template v-else>
                                <label
                                    class="flex items-center gap-1.5 text-xs text-gray-600 flex-shrink-0"
                                >
                                    <input
                                        type="checkbox"
                                        :checked="m.can_view_submissions"
                                        @change="
                                            updateMember(m, {
                                                can_view_submissions: $event.target.checked,
                                            })
                                        "
                                        class="h-3.5 w-3.5 rounded border-gray-300 text-indigo-600 focus:ring-indigo-600"
                                    />
                                    {{ t("projects.app_builder.access.can_view_submissions") }}
                                </label>
                                <div class="w-36 flex-shrink-0">
                                    <BaseSelect
                                        size="sm"
                                        :model-value="m.max_perm_level || 0"
                                        @update:model-value="
                                            updateMember(m, { max_perm_level: Number($event) })
                                        "
                                        :options="memberPermOptions"
                                    />
                                </div>
                                <button
                                    @click="removeMember(m.user_id)"
                                    class="p-1 rounded hover:bg-red-50 text-gray-300 hover:text-red-500 transition-colors"
                                >
                                    <XMarkIcon class="h-4 w-4" />
                                </button>
                            </template>
                        </div>
                    </div>
                </div>
                <p v-else-if="!membersLoading" class="text-sm text-gray-400">
                    {{ t("projects.app_builder.access.no_members") }}
                </p>
            </div>
        </div>

        <!-- Settings tab -->
        <div v-else-if="activeTab === 'settings'" class="flex-1 overflow-y-auto p-6">
            <div class="max-w-lg flex flex-col gap-5">
                <div>
                    <label class="block text-xs font-medium text-gray-600 mb-1">{{
                        t("projects.app_builder.settings.name")
                    }}</label>
                    <input
                        v-model="currentApp.name"
                        class="block w-full rounded-md border border-gray-300 px-3 py-1.5 text-sm text-gray-900 focus:outline-none focus:ring-2 focus:ring-inset focus:ring-indigo-600"
                        :placeholder="t('projects.app_builder.app_name_placeholder')"
                    />
                </div>
                <div>
                    <label class="block text-xs font-medium text-gray-600 mb-1">{{
                        t("projects.app_builder.settings.description")
                    }}</label>
                    <textarea
                        v-model="currentApp.description"
                        rows="3"
                        class="block w-full rounded-md border border-gray-300 px-3 py-1.5 text-sm text-gray-900 focus:outline-none focus:ring-2 focus:ring-inset focus:ring-indigo-600 resize-none"
                        :placeholder="t('projects.app_builder.settings.description_placeholder')"
                    />
                </div>
                <div class="py-3 border-t border-gray-100">
                    <p class="text-sm font-medium text-gray-700 mb-2">
                        {{ t("projects.app_builder.settings.access_mode") }}
                    </p>
                    <div class="flex flex-col gap-2">
                        <label
                            v-for="mode in ['workspace', 'members_only']"
                            :key="mode"
                            class="flex items-start gap-3 rounded-md border p-3 cursor-pointer transition-colors"
                            :class="
                                currentApp.accessMode === mode
                                    ? 'border-indigo-500 bg-indigo-50'
                                    : 'border-gray-200 hover:border-gray-300'
                            "
                            @click="currentApp.accessMode = mode"
                        >
                            <span
                                class="mt-0.5 flex h-4 w-4 shrink-0 items-center justify-center rounded-full border-2 transition-colors"
                                :class="
                                    currentApp.accessMode === mode
                                        ? 'border-indigo-600'
                                        : 'border-gray-300'
                                "
                            >
                                <span
                                    v-if="currentApp.accessMode === mode"
                                    class="h-2 w-2 rounded-full bg-indigo-600"
                                />
                            </span>
                            <span class="flex flex-col">
                                <span
                                    class="text-xs font-semibold"
                                    :class="
                                        currentApp.accessMode === mode
                                            ? 'text-indigo-700'
                                            : 'text-gray-700'
                                    "
                                >
                                    {{ t("projects.app_builder.settings.access_" + mode) }}
                                </span>
                                <span class="text-xs text-gray-400 mt-0.5">{{
                                    t("projects.app_builder.settings.access_" + mode + "_desc")
                                }}</span>
                            </span>
                        </label>
                    </div>
                </div>
                <div class="py-3 border-t border-gray-100 flex flex-col gap-4">
                    <p class="text-sm font-medium text-gray-700">
                        {{ t("projects.app_builder.settings.after_submit") }}
                    </p>
                    <div>
                        <label class="block text-xs font-medium text-gray-600 mb-1">{{
                            t("projects.app_builder.settings.success_message")
                        }}</label>
                        <textarea
                            v-model="currentApp.success_message"
                            rows="2"
                            class="block w-full rounded-md border border-gray-300 px-3 py-1.5 text-sm text-gray-900 focus:outline-none focus:ring-2 focus:ring-inset focus:ring-indigo-600 resize-none"
                            :placeholder="
                                t('projects.app_builder.settings.success_message_placeholder')
                            "
                        />
                        <p class="mt-1 text-xs text-gray-400">
                            {{ t("projects.app_builder.settings.success_message_desc") }}
                        </p>
                    </div>
                </div>
            </div>
        </div>
        <!-- Section type change warning dialog -->
        <TransitionRoot as="template" :show="typeChangeConfirm.show">
            <Dialog class="relative z-50" @close="typeChangeConfirm.show = false">
                <TransitionChild
                    as="template"
                    enter="ease-out duration-300"
                    enter-from="opacity-0"
                    enter-to="opacity-100"
                    leave="ease-in duration-200"
                    leave-from="opacity-100"
                    leave-to="opacity-0"
                >
                    <div class="fixed inset-0 bg-gray-500/75 transition-opacity" />
                </TransitionChild>
                <div class="fixed inset-0 z-10 w-screen overflow-y-auto">
                    <div
                        class="flex min-h-full items-end justify-center p-4 text-center sm:items-center sm:p-0"
                    >
                        <TransitionChild
                            as="template"
                            enter="ease-out duration-300"
                            enter-from="opacity-0 translate-y-4 sm:translate-y-0 sm:scale-95"
                            enter-to="opacity-100 translate-y-0 sm:scale-100"
                            leave="ease-in duration-200"
                            leave-from="opacity-100 translate-y-0 sm:scale-100"
                            leave-to="opacity-0 translate-y-4 sm:translate-y-0 sm:scale-95"
                        >
                            <DialogPanel
                                class="relative transform overflow-hidden rounded-lg bg-white px-4 pb-4 pt-5 text-left shadow-xl transition-all sm:my-8 sm:w-full sm:max-w-lg sm:p-6"
                            >
                                <div class="sm:flex sm:items-start">
                                    <div
                                        class="mx-auto flex size-12 shrink-0 items-center justify-center rounded-full bg-amber-100 sm:mx-0 sm:size-10"
                                    >
                                        <ExclamationTriangleIcon
                                            class="size-6 text-amber-600"
                                            aria-hidden="true"
                                        />
                                    </div>
                                    <div class="mt-3 text-center sm:ml-4 sm:mt-0 sm:text-left">
                                        <DialogTitle
                                            as="h3"
                                            class="text-base font-semibold text-gray-900"
                                        >
                                            {{
                                                t("projects.app_builder.section_type_change_title")
                                            }}
                                        </DialogTitle>
                                        <div class="mt-2">
                                            <p class="text-sm text-gray-500">
                                                {{
                                                    t(
                                                        "projects.app_builder.section_type_change_message",
                                                    )
                                                }}
                                            </p>
                                        </div>
                                    </div>
                                </div>
                                <div class="mt-5 sm:mt-4 sm:flex sm:flex-row-reverse">
                                    <button
                                        type="button"
                                        class="inline-flex w-full justify-center rounded-md bg-amber-600 px-3 py-2 text-sm font-semibold text-white shadow-sm hover:bg-amber-500 sm:ml-3 sm:w-auto"
                                        @click="confirmTypeChange"
                                    >
                                        {{ t("projects.app_builder.section_type_change_confirm") }}
                                    </button>
                                    <button
                                        type="button"
                                        class="mt-3 inline-flex w-full justify-center rounded-md bg-white px-3 py-2 text-sm font-semibold text-gray-900 shadow-sm ring-1 ring-inset ring-gray-300 hover:bg-gray-50 sm:mt-0 sm:w-auto"
                                        @click="typeChangeConfirm.show = false"
                                    >
                                        {{ t("common.button.cancel") }}
                                    </button>
                                </div>
                            </DialogPanel>
                        </TransitionChild>
                    </div>
                </div>
            </Dialog>
        </TransitionRoot>
    </div>
</template>

<script setup>
import { t } from "@/i18n/index.js";
import { ref, computed, watch, onMounted } from "vue";
import { Dialog, DialogPanel, DialogTitle, TransitionChild, TransitionRoot } from "@headlessui/vue";
import { useRoute, useRouter } from "vue-router";
import { useWorkspaceRolesStore } from "@/store/workspaceRoles";
import { useAppBuilder } from "@/composables/projects/useAppBuilder";
import { useAppMembersTab } from "@/composables/projects/useAppMembersTab";
import { useAppSubmissionsTab } from "@/composables/projects/useAppSubmissionsTab";
import { useAppPreview } from "@/composables/projects/useAppPreview";
import { useAppBuilderColumnResize } from "@/composables/projects/useAppBuilderColumnResize";
import draggable from "vuedraggable";
import SectionCard from "@/components/Projects/AppBuilder/SectionCard.vue";
import DatePicker from "@/components/DatePicker/DatePicker.vue";
import BaseSelect from "@/components/BaseSelect.vue";
import BaseButton from "@/components/BaseButton.vue";
import AppSectionFieldInput from "@/components/Projects/AppBuilder/AppSectionFieldInput.vue";
import UserAvatarWithText from "@/components/UserAvatarWithText.vue";
import SubmitterBadge from "@/components/Projects/SubmitterBadge.vue";
import {
    formatAutoNumberPreview,
    linkedPickerTableId,
    SYSTEM_FIELDS,
} from "@/utils/projects/appSectionSync";
import {
    RectangleGroupIcon,
    PlusIcon,
    ArrowLeftIcon,
    TableCellsIcon,
    CheckIcon,
    InboxIcon,
    XMarkIcon,
    LinkIcon,
    ChevronDownIcon,
    ChevronRightIcon,
    ExclamationTriangleIcon,
} from "@heroicons/vue/24/outline";
import { getFileName, fileTypeOf } from "@/utils/projects/files";
import useDateOperations from "@/composables/useDateOperations.js";

const rolesStore = useWorkspaceRolesStore();

const route = useRoute();
const router = useRouter();
const dateOps = useDateOperations();

const {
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
} = useAppBuilder(
    computed(() => route.params.id),
    computed(() => route.params.appId),
    router,
    computed(() => sessions.value.length),
);

const memberPermOptions = computed(() => [
    { value: 0, label: t.value("projects.app_builder.perm.everyone") },
    { value: 1, label: t.value("projects.app_builder.perm.restricted") },
    { value: 2, label: t.value("projects.app_builder.perm.confidential") },
    { value: 3, label: t.value("projects.app_builder.perm.level_n", { n: 3 }) },
    { value: 4, label: t.value("projects.app_builder.perm.level_n", { n: 4 }) },
    { value: 5, label: t.value("projects.app_builder.perm.level_n", { n: 5 }) },
]);

const dateFromOpen = ref(false);
const dateToOpen = ref(false);
const {
    sessions,
    sessionsTotal,
    sessionsLoading,
    sessionLimit,
    sessionOffset,
    sessionDateFrom,
    sessionDateTo,
    expandedSession,
    sessionDetail,
    sessionDetailLoading,
    loadSessions,
    applySessionFilter,
    clearSessionFilter,
    prevSessionPage,
    nextSessionPage,
    exportSessionsCSV,
    toggleSessionDetail,
    openLinkedTask,
    openSubmissionFile,
    formatDetailDate,
    formatDetailCell,
    sessionDetailTotals,
    secNumericTotals,
} = useAppSubmissionsTab(
    computed(() => route.params.id),
    computed(() => route.params.appId),
    computed(() => currentApp.value),
);
const {
    appMembers,
    membersLoading,
    memberSearch,
    memberSearchResults,
    loadMembers,
    searchWorkspaceMembers,
    addMember,
    updateMember,
    removeMember,
} = useAppMembersTab(
    computed(() => route.params.id),
    computed(() => route.params.appId),
    computed(() => currentApp.value?.created_by),
);
const {
    previewData,
    previewListData,
    previewFieldType,
    previewSectionTotals,
    previewFieldVisible,
    addPreviewRow,
    removePreviewRow,
    onPreviewLinkedFieldChange,
    previewAggregatedTotals,
    loadPreviewListSections,
    tableColumns,
    tableColumnWidth,
} = useAppPreview(
    computed(() => visibleSections.value),
    computed(() => currentApp.value),
);
const { startResize } = useAppBuilderColumnResize();

// A single-select/multi-select field needs the add/remove link-sync
// onPreviewLinkedFieldChange does; every other field type is a plain
// in-place write to the preview row.
function onPreviewFieldInput(section, rowIdx, field, value) {
    const type = previewFieldType(field);

    if (type === "single-select" || type === "multi-select") {
        onPreviewLinkedFieldChange(section, rowIdx, field, value);
    } else {
        previewData[section.id][rowIdx][field.name] = value;
    }
}

watch(
    () => route.params.appId,
    (appId) => {
        if (appId) loadAppWithSections(appId);
        if (appId && activeTab.value === "access") loadMembers();
        if (appId && activeTab.value === "submissions") loadSessions();
        if (appId && activeTab.value === "preview") loadPreviewListSections();
    },
    { immediate: true },
);

watch(activeTab, (tab) => {
    if (tab === "submissions") loadSessions();
    if (tab === "access") loadMembers();
    if (tab === "preview") loadPreviewListSections();
});

onMounted(loadApps);
</script>

<style scoped>
.sub-layout {
    flex: 1;
    overflow-y: auto;
    padding: 24px;
}
.sub-empty {
    text-align: center;
    color: #9ca3af;
    padding: 60px 0;
    font-size: 0.9rem;
}
.sub-table {
    width: 100%;
    border-collapse: collapse;
    font-size: 0.875rem;
    background: #fff;
}
.sub-table thead {
    background: #f3f4f6;
}
.sub-table > thead > tr > th {
    text-align: left;
    padding: 10px 12px;
    font-size: 0.75rem;
    font-weight: 600;
    color: #111827;
    border-bottom: 1px solid #e5e7eb;
    white-space: nowrap;
}
.sub-table > tbody > tr {
    border-bottom: 1px solid #e5e7eb;
}
.sub-table > tbody > tr:hover {
    background: #fafbfc;
}
.sub-detail-cell table tr:hover {
    background: inherit;
}
.sub-table td {
    padding: 10px 12px;
    font-size: 0.75rem;
    color: #6b7280;
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
    max-width: 200px;
}
.sub-table td.sub-detail-cell {
    padding: 16px 16px;
    white-space: normal;
    overflow: visible;
    max-width: none;
    color: #111827;
}
.sub-table td.sub-chevron-cell {
    width: 36px;
    padding: 10px 12px;
    text-align: right;
    overflow: visible;
    max-width: none;
}
.sub-expanded-row {
    box-shadow: inset 3px 0 0 #818cf8;
}
.inv-header-grid {
    display: grid;
    grid-template-columns: repeat(auto-fill, minmax(180px, 1fr));
    gap: 10px 20px;
    padding: 4px 0;
}
.inv-field {
    display: flex;
    flex-direction: column;
    gap: 2px;
    align-items: flex-start;
}
.inv-field-label {
    font-size: 0.65rem;
    font-weight: 600;
    text-transform: uppercase;
    letter-spacing: 0.05em;
    color: #9ca3af;
}
.inv-field-value {
    font-size: 0.8rem;
    color: #111827;
}

.inv-totals-card {
    margin-top: 10px;
    margin-bottom: 10px;
    border: 1px solid #d1d5db;
    border-radius: 6px;
    padding: 10px 14px;
    background: #f9fafb;
    display: flex;
    flex-direction: column;
    gap: 5px;
    max-width: 280px;
    margin-left: auto;
    box-shadow: 0 1px 3px rgba(0, 0, 0, 0.06);
}
.inv-totals-row {
    display: flex;
    justify-content: space-between;
    align-items: center;
    gap: 16px;
    font-size: 0.78rem;
}
.inv-totals-row--grand {
    border-top: 1px solid #d1d5db;
    padding-top: 5px;
    margin-top: 2px;
}
.inv-totals-label {
    color: #6b7280;
    font-weight: 500;
}
.inv-totals-value {
    color: #111827;
    font-weight: 700;
    font-variant-numeric: tabular-nums;
}
.inv-totals-row--grand .inv-totals-label,
.inv-totals-row--grand .inv-totals-value {
    font-size: 0.85rem;
    color: #111827;
}

.totals-footer {
    border-top: 1px solid #e5e7eb;
    padding-top: 0.5rem;
    padding-bottom: 0.5rem;
    display: flex;
    flex-direction: column;
    gap: 0.25rem;
    align-items: flex-end;
}
.totals-row {
    display: flex;
    align-items: center;
    gap: 1rem;
    font-size: 0.8rem;
}
.totals-label {
    color: #6b7280;
    font-weight: 500;
}
.totals-value {
    color: #111827;
    font-weight: 600;
    min-width: 80px;
    text-align: right;
    font-variant-numeric: tabular-nums;
}
.invoice-totals-summary {
    border: 1px solid #e5e7eb;
    border-radius: 0.5rem;
    padding: 0.75rem 1rem;
    display: flex;
    flex-direction: column;
    gap: 0.375rem;
    background: #f9fafb;
    margin-top: 0.5rem;
    margin-bottom: 0.75rem;
}
.invoice-totals-row {
    display: flex;
    justify-content: space-between;
    align-items: center;
    font-size: 0.85rem;
}
.invoice-totals-row--total {
    border-top: 1px solid #e5e7eb;
    padding-top: 0.375rem;
    margin-top: 0.125rem;
}
.invoice-totals-label {
    color: #6b7280;
    font-weight: 500;
}
.invoice-totals-value {
    color: #111827;
    font-weight: 700;
    font-variant-numeric: tabular-nums;
}
.invoice-totals-row--total .invoice-totals-label,
.invoice-totals-row--total .invoice-totals-value {
    font-size: 0.95rem;
    color: #111827;
}

/* Repeating section table mode (preview) */
.rep-table {
    width: 100%;
    border-collapse: collapse;
    font-size: 0.8rem;
}
.rep-table thead th {
    position: relative;
    padding: 0.3rem 0.25rem;
    text-align: left;
    font-size: 0.7rem;
    font-weight: 600;
    color: #6b7280;
    border-bottom: 1px solid #e5e7eb;
    white-space: nowrap;
}
.rep-th-resize-handle {
    position: absolute;
    inset: 0 0 0 auto;
    z-index: 10;
    display: flex;
    width: 8px;
    align-items: center;
    justify-content: center;
    cursor: col-resize;
    border: 0;
    background: transparent;
    padding: 0;
    outline: none;
}
.rep-th-resize-handle:hover .rep-th-resize-bar,
.rep-th-resize-handle:active .rep-th-resize-bar {
    opacity: 1;
}
.rep-th-resize-bar {
    height: calc(100% - 8px);
    width: 2px;
    border-radius: 9999px;
    background: #6366f1;
    opacity: 0;
    transition: opacity 0.15s;
}
/* The wrapper already has its own 1rem edge padding (matches the
   vertical form layout's fields container) — a first/last column's own
   side padding on top of that would double up the row's outer edge,
   unlike every column's inner edge, which still needs it to space
   columns apart. */
.rep-table thead th:first-child,
.rep-table tbody tr td:first-child {
    padding-left: 0;
}
.rep-table thead th:nth-last-child(2),
.rep-table tbody tr td:nth-last-child(2) {
    padding-right: 0;
}
.rep-table tbody tr td {
    padding: 0.25rem;
    vertical-align: middle;
    border-bottom: 1px solid #e5e7eb;
}
.rep-table-action-th {
    width: 28px;
}
.rep-table-action-td {
    width: 28px;
    text-align: center;
}
.rep-remove-btn {
    display: inline-flex;
    align-items: center;
    justify-content: center;
    width: 20px;
    height: 20px;
    border: none;
    background: transparent;
    color: #d1d5db;
    font-size: 1rem;
    cursor: pointer;
}
.rep-remove-btn:hover {
    color: #ef4444;
}
.rep-detail-row td {
    background: #f9fafb;
}
.rep-table td :deep(.plp-display) {
    flex-wrap: nowrap;
}
.rep-table td :deep(.plp-placeholder) {
    font-size: 13px;
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
}
</style>
