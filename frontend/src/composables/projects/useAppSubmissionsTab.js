// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

import { computed, ref, watch } from "vue";
import appService from "@/services/appService";
import workspaceService from "@/services/workspaceService";
import officeService from "@/services/officeService";
import { useAlertStore } from "@/store/alerts";
import { useWorkspaceStore } from "@/store/workspaces";
import { useOfficeStore } from "@/store/office";
import { useMediaStore } from "@/store/media";
import { useUserStore } from "@/store/user";
import { extractErrorMessage } from "@/utils/errors";
import { useLatestRequest } from "@/composables/useLatestRequest";
import { getFileExtension, getFileName, isViewable } from "@/utils/projects/files";
import { toNumber } from "@/utils/projects/formulas";
import { columnTotal } from "@/utils/projects/appSectionSync";

export function useAppSubmissionsTab(workspaceId, appId, currentApp) {
    const alertStore = useAlertStore();
    const workspaceStore = useWorkspaceStore();
    const officeStore = useOfficeStore();
    const mediaStore = useMediaStore();
    const userStore = useUserStore();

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
    const sessionsRequest = useLatestRequest();
    const detailRequest = useLatestRequest();

    const sessionPage = computed(() => Math.floor(sessionOffset.value / sessionLimit.value) + 1);

    const dateParams = computed(() => {
        const params = {};

        if (sessionDateFrom.value) {
            params.date_from = Math.floor(
                new Date(`${sessionDateFrom.value}T00:00:00`).getTime() / 1000,
            );
        }

        if (sessionDateTo.value) {
            params.date_to = Math.floor(
                new Date(`${sessionDateTo.value}T23:59:59`).getTime() / 1000,
            );
        }

        return params;
    });

    const exportUrl = computed(() => {
        const url = `/api/workspaces/${workspaceId.value}/apps/${appId.value}/sessions/export`;
        const params = new URLSearchParams(dateParams.value);

        // The file's dates read as the user's own time zone and clock show
        // them, as the form export's do.
        if (userStore.getTimezone) params.set("tz", userStore.getTimezone);
        params.set("clock", userStore.getClockDisplay);

        const query = params.toString();

        return query ? `${url}?${query}` : url;
    });

    async function loadSessions() {
        if (!appId.value || !workspaceId.value) return;

        const current = sessionsRequest.start();

        sessionsLoading.value = true;
        try {
            const params = {
                limit: sessionLimit.value,
                offset: sessionOffset.value,
                ...dateParams.value,
            };

            const res = await appService.getAppSessions(workspaceId.value, appId.value, params);

            if (!current.isCurrent()) return;

            sessions.value = res?.data?.sessions || [];
            sessionsTotal.value = res?.data?.total || 0;
        } catch (err) {
            if (current.isCurrent()) alertStore.showError(extractErrorMessage(err));
        } finally {
            if (current.isCurrent()) sessionsLoading.value = false;
        }
    }

    function goToSessionPage(page) {
        sessionOffset.value = (page - 1) * sessionLimit.value;
        loadSessions();
    }

    async function toggleSessionDetail(sessionId) {
        const current = detailRequest.start();

        if (expandedSession.value === sessionId) {
            expandedSession.value = null;
            sessionDetail.value = null;
            sessionDetailLoading.value = false;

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

            if (current.isCurrent()) sessionDetail.value = res?.data || null;
        } catch (err) {
            if (current.isCurrent()) alertStore.showError(extractErrorMessage(err));
        } finally {
            if (current.isCurrent()) sessionDetailLoading.value = false;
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

    // A submission's totals, read from its form rows, shown once below the
    // rows they add up: targets are the form fields they fill (left out of
    // the form's own list), below the totals by the section they add up, and
    // summed that section's columns already added into one.
    const sessionDetailTotals = computed(() => {
        const layout = { targets: new Set(), below: {}, summed: {} };

        for (const sec of sessionDetail.value?.sections || []) {
            if (sec.section_type !== "form" || !sec.tasks?.length) continue;
            const appSec = currentApp.value?.sections?.find((s) => s.id === sec.section_id);
            const fieldMap = Object.fromEntries((appSec?.fields || []).map((f) => [f.name, f]));

            for (const rule of appSec?.aggregationRules || []) {
                const source = rule.source_section_id;

                layout.targets.add(`${sec.section_id}:${rule.target_field}`);
                (layout.below[source] ||= []).push({
                    label: fieldMap[rule.target_field]?.label || rule.target_field,
                    value: Math.round((toNumber(sec.tasks[0][rule.target_field]) || 0) * 100) / 100,
                });
                if ((rule.op || "SUM") === "SUM") {
                    (layout.summed[source] ||= new Set()).add(rule.source_field);
                }
            }
        }

        return layout;
    });

    function secNumericTotals(sec) {
        const rows = sec.tasks || [];

        if (!rows.length) return null;
        // Only sum calculations-type fields — decimals could be rates/percentages, not amounts.
        const summed = sessionDetailTotals.value.summed[sec.section_id] || new Set();
        const numFields = (sec.headers || []).filter(
            (h) => h.visible && h.field_type === "calculations" && !summed.has(h.header_name),
        );

        if (!numFields.length) return null;
        const totals = {};

        // As on the app page: a calculation that gives text or TRUE/FALSE
        // has no total, and an error value in a column is its total.
        for (const h of numFields) {
            const total = columnTotal(rows.map((row) => row[h.header_name]));

            if (total !== null) totals[h.header_name] = total;
        }

        return Object.keys(totals).length ? totals : null;
    }

    watch([sessionDateFrom, sessionDateTo], () => {
        sessionOffset.value = 0;
        loadSessions();
    });

    return {
        sessions,
        sessionsTotal,
        sessionsLoading,
        sessionLimit,
        sessionPage,
        sessionDateFrom,
        sessionDateTo,
        exportUrl,
        expandedSession,
        sessionDetail,
        sessionDetailLoading,
        loadSessions,
        goToSessionPage,
        toggleSessionDetail,
        openLinkedTask,
        openSubmissionFile,
        sessionDetailTotals,
        secNumericTotals,
    };
}
