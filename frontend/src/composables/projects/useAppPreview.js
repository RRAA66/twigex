// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

import { computed, reactive, watch } from "vue";
import appService from "@/services/appService";
import { useAlertStore } from "@/store/alerts";
import { extractErrorMessage } from "@/utils/errors";
import {
    applyLinkedFieldChange,
    computeAggregatedTotals,
    computeSectionTotals,
    isFieldVisible,
    recomputeSectionCalcFields,
    resolveSectionFieldType,
    SYSTEM_FIELDS,
    syncCrossSectionAggregation,
    syncNameFill,
    tableColumns,
    tableColumnWidth,
} from "@/utils/projects/appSectionSync";

// App Builder's Preview tab — a fully local simulation of the public page,
// reusing the same section-sync logic (via appSectionSync.js) against its
// own previewData store instead of a real submission's formData. Extracted
// from AppBuilderView.vue. visibleSections/currentApp are the live computeds
// from the builder's app state.
export function useAppPreview(visibleSections, currentApp) {
    const alertStore = useAlertStore();

    const previewData = reactive({});
    const previewListData = reactive({});

    function previewFieldType(field) {
        return resolveSectionFieldType(field);
    }

    function previewSectionTotals(section) {
        return computeSectionTotals(previewData, section);
    }

    function previewFieldVisible(field, row) {
        return isFieldVisible(field, row);
    }

    function makePreviewRow(section) {
        const row = {};

        for (const f of section.fields.filter(
            (f) => f.visible && !SYSTEM_FIELDS.includes(f.name),
        )) {
            row[f.name] = "";
        }

        return row;
    }

    function initPreviewData() {
        for (const s of visibleSections.value) {
            previewData[s.id] = [makePreviewRow(s)];
        }
    }

    function addPreviewRow(sectionId, section) {
        previewData[sectionId] = [...(previewData[sectionId] || []), makePreviewRow(section)];
    }

    function removePreviewRow(sectionId, rowIdx) {
        previewData[sectionId] = (previewData[sectionId] || []).filter((_, i) => i !== rowIdx);
    }

    function onPreviewLinkedFieldChange(section, rowIdx, field, newValue) {
        applyLinkedFieldChange(previewData, section, rowIdx, field, newValue);
    }

    function recomputePreviewCalcFields(sectionId, section) {
        recomputeSectionCalcFields(previewData, sectionId, section);
    }

    function previewCrossSectionSync() {
        syncCrossSectionAggregation(previewData, visibleSections.value);
    }

    function previewSyncNameFill() {
        syncNameFill(previewData, visibleSections.value);
    }

    const previewAggregatedTotals = computed(() =>
        computeAggregatedTotals(previewData, visibleSections.value),
    );

    watch(
        previewData,
        () => {
            for (const section of visibleSections.value) {
                if (section.sectionType !== "form" && section.sectionType !== "repeating") continue;
                recomputePreviewCalcFields(section.id, section);
            }

            previewCrossSectionSync();
            previewSyncNameFill();
        },
        { deep: true },
    );

    watch(visibleSections, initPreviewData, { immediate: true });

    async function loadPreviewListSections() {
        const token = currentApp.value?.public_token;

        if (!token) return;
        for (const s of visibleSections.value) {
            if (s.sectionType !== "list") continue;
            try {
                const res = await appService.getPublicAppListSection(token, s.id);

                previewListData[s.id] = res?.data || { columns: [], rows: [] };
            } catch (err) {
                previewListData[s.id] = { columns: [], rows: [] };
                alertStore.showError(extractErrorMessage(err));
            }
        }
    }

    return {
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
    };
}
