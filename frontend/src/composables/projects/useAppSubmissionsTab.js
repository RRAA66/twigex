// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

import { computed, ref } from "vue";
import appService from "@/services/appService";
import workspaceService from "@/services/workspaceService";
import officeService from "@/services/officeService";
import { useAlertStore } from "@/store/alerts";
import { useWorkspaceStore } from "@/store/workspaces";
import { useOfficeStore } from "@/store/office";
import { useMediaStore } from "@/store/media";
import { extractErrorMessage } from "@/utils/errors";
import { getFileExtension, getFileName, isViewable } from "@/utils/projects/files";
import { toNumber } from "@/utils/projects/formulas";
import useDateOperations from "@/composables/useDateOperations.js";

// App Builder's Submissions tab: session list/filter/pagination, CSV export,
// session detail (with its own read-only totals), and submitted-file
// opening — extracted from AppBuilderView.vue. currentApp is the live
// computed app (for aggregation-rule lookups in formSectionTotals).
export function useAppSubmissionsTab(workspaceId, appId, currentApp) {
    const alertStore = useAlertStore();
    const workspaceStore = useWorkspaceStore();
    const officeStore = useOfficeStore();
    const mediaStore = useMediaStore();
    const dateOps = useDateOperations();

    const sessions = ref([]);
    const sessionsTotal = ref(0);
    const sessionsLoading = ref(false);
    const sessionLimit = ref(50);
    const sessionOffset = ref(0);
    const sessionDateFrom = ref("");
    const sessionDateTo = ref("");
    const expandedSession = ref(null);
    const sessionDetail = ref(null);
    const sessionDetailLoading = ref(false);

    async function loadSessions() {
        if (!appId.value || !workspaceId.value) return;
        sessionsLoading.value = true;
        try {
            const params = {
                limit: sessionLimit.value,
                offset: sessionOffset.value,
            };

            if (sessionDateFrom.value) {
                params.date_from = Math.floor(new Date(sessionDateFrom.value).getTime() / 1000);
            }

            if (sessionDateTo.value) {
                // Include the full end day (add 86399 seconds to get end-of-day)
                params.date_to = Math.floor(new Date(sessionDateTo.value).getTime() / 1000) + 86399;
            }

            const res = await appService.getAppSessions(workspaceId.value, appId.value, params);

            sessions.value = res?.data?.sessions || [];
            sessionsTotal.value = res?.data?.total || 0;
        } catch (err) {
            alertStore.showError(extractErrorMessage(err));
        } finally {
            sessionsLoading.value = false;
        }
    }

    function applySessionFilter() {
        sessionOffset.value = 0;
        loadSessions();
    }

    function clearSessionFilter() {
        sessionDateFrom.value = "";
        sessionDateTo.value = "";
        sessionOffset.value = 0;
        loadSessions();
    }

    function prevSessionPage() {
        sessionOffset.value = Math.max(0, sessionOffset.value - sessionLimit.value);
        loadSessions();
    }

    function nextSessionPage() {
        sessionOffset.value = sessionOffset.value + sessionLimit.value;
        loadSessions();
    }

    async function exportSessionsCSV() {
        try {
            const { data } = await appService.exportAppSessionsCSV(workspaceId.value, appId.value);
            const blob = new Blob([data], { type: "text/csv" });
            const url = URL.createObjectURL(blob);
            const a = document.createElement("a");

            a.href = url;
            a.download = "submissions.csv";
            a.click();
            URL.revokeObjectURL(url);
        } catch (err) {
            alertStore.showError(extractErrorMessage(err));
        }
    }

    async function toggleSessionDetail(sessionId) {
        if (expandedSession.value === sessionId) {
            expandedSession.value = null;
            sessionDetail.value = null;

            return;
        }

        expandedSession.value = sessionId;
        sessionDetail.value = null;
        sessionDetailLoading.value = true;
        try {
            const res = await appService.getSessionDetail(
                workspaceId.value,
                appId.value,
                sessionId,
            );

            sessionDetail.value = res?.data || null;
        } catch (err) {
            alertStore.showError(extractErrorMessage(err));
        } finally {
            sessionDetailLoading.value = false;
        }
    }

    function openLinkedTask(item, tableId) {
        if (!item?.id || !tableId) return;
        workspaceStore.setTableID(tableId);
        workspaceService
            .getItemForTableByID({
                workspace_id: workspaceId.value,
                table_id: tableId,
                task_id: item.id,
            })
            .then((res) => {
                workspaceStore.setSelectedItem(res.data.item);
                workspaceStore.setFullViewHeaders(res.data.headers);
                workspaceStore.setFullTask(true);
            })
            .catch((err) => alertStore.showError(extractErrorMessage(err)));
    }

    const downloadFile = async (file) => {
        if (!file.id) return;
        const url = `/api/workspaces/${workspaceId.value}/file/${file.id}`;
        const response = await fetch(url);

        if (!response.ok) return;
        const blob = await response.blob();
        const downloadUrl = window.URL.createObjectURL(blob);
        const link = document.createElement("a");

        link.href = downloadUrl;
        link.download = getFileName(file);
        document.body.appendChild(link);
        link.click();
        document.body.removeChild(link);
        window.URL.revokeObjectURL(downloadUrl);
    };

    async function openSubmissionFile(file, allFiles) {
        if (isViewable(file)) {
            const mediaFiles = await Promise.all(
                allFiles.map(async (f) => ({
                    ...f,
                    url:
                        f.url || (f.id ? `/api/workspaces/${workspaceId.value}/file/${f.id}` : "#"),
                })),
            );
            const idx = allFiles.findIndex((f) => f.id === file.id);

            mediaStore.openViewer(mediaFiles, idx >= 0 ? idx : 0);
        } else {
            officeService
                .supportFileType(file.type || getFileExtension(file.name))
                .then((res) => {
                    if (res.data) {
                        officeService.openFile(file.id, "appBuilder").then((res) => {
                            officeStore.openOffice(res.data);
                        });
                    } else {
                        downloadFile(file);
                    }
                })
                .catch(() => downloadFile(file));
        }
    }

    function formatDetailDate(val) {
        if (!val) return "—";

        return dateOps.getDate(dateOps.getTimestampFromDateString(val)) || "—";
    }

    function formatDetailCell(val) {
        if (val === null || val === undefined) return "";
        if (typeof val === "object" && !Array.isArray(val) && val?.name !== undefined)
            return [val.name, val.lastname].filter(Boolean).join(" ") || val.name;
        if (typeof val === "object" && !Array.isArray(val) && val?.name) return val.name;
        if (Array.isArray(val)) return val.map((v) => v?.name || String(v)).join(", ");

        return String(val);
    }

    // Read-only totals for a submitted session's detail view — distinct from
    // appSectionSync's live-edit totals (these read one already-submitted
    // task row, not an editable array of rows).
    function formSectionTotals(sec) {
        if (sec.section_type !== "form" || !sec.tasks?.length) return null;
        const appSec = currentApp.value?.sections?.find((s) => s.id === sec.section_id);
        const rules = appSec?.aggregationRules || [];

        if (!rules.length) return null;
        const task = sec.tasks[0];
        const fieldMap = Object.fromEntries((appSec?.fields || []).map((f) => [f.name, f]));
        const items = rules
            .map((rule) => ({
                label: fieldMap[rule.target_field]?.label || rule.target_field,
                value: Math.round((toNumber(task[rule.target_field]) || 0) * 100) / 100,
            }))
            .filter((item) => item.value !== 0);

        return items.length ? items : null;
    }

    // Returns [{label, value}] driven by aggregation_rules on the matching app section.
    const sessionDetailTotals = computed(() => {
        if (!sessionDetail.value) return [];
        const formSec = sessionDetail.value.sections?.find((s) => s.section_type === "form");

        return formSec ? formSectionTotals(formSec) || [] : [];
    });

    function secNumericTotals(sec) {
        const rows = sec.tasks || [];

        if (!rows.length) return null;
        // Only sum calculations-type fields — decimals could be rates/percentages, not amounts.
        const numFields = (sec.headers || []).filter(
            (h) => h.visible && h.field_type === "calculations",
        );

        if (!numFields.length) return null;
        const totals = {};

        for (const h of numFields) {
            totals[h.header_name] = rows.reduce(
                (sum, row) => sum + (toNumber(row[h.header_name]) || 0),
                0,
            );
        }

        return totals;
    }

    return {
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
        formSectionTotals,
        secNumericTotals,
    };
}
