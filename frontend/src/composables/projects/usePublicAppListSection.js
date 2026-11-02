// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

import { reactive } from "vue";
import appService from "@/services/appService";
import { useAlertStore } from "@/store/alerts";
import { extractErrorMessage } from "@/utils/errors";

const emptyPage = () => ({ columns: [], rows: [], total: 0, page: 1, limit: 15 });

// Paginated, searchable "list" section data for App Builder's public page —
// extracted from PublicApp.vue.
export function usePublicAppListSection() {
    const alertStore = useAlertStore();

    const listData = reactive({});
    const listSearch = reactive({});
    const listLoading = reactive({});
    const listSearchTimers = {};

    async function loadListSection(token, sectionId) {
        try {
            const res = await appService.getPublicAppListSection(token, sectionId, 1, 15);

            listData[sectionId] = res?.data || emptyPage();
        } catch (err) {
            listData[sectionId] = emptyPage();
            alertStore.showError(extractErrorMessage(err));
        }
    }

    async function loadMoreList(token, sectionId) {
        const current = listData[sectionId];

        if (!current || listLoading[sectionId]) return;
        listLoading[sectionId] = true;
        try {
            const nextPage = (current.page || 1) + 1;
            const res = await appService.getPublicAppListSection(
                token,
                sectionId,
                nextPage,
                current.limit || 15,
                listSearch[sectionId] || "",
            );
            const data = res?.data || {};

            listData[sectionId] = {
                ...data,
                rows: [...(current.rows || []), ...(data.rows || [])],
            };
        } catch (err) {
            alertStore.showError(extractErrorMessage(err));
        } finally {
            listLoading[sectionId] = false;
        }
    }

    function onListSearch(token, sectionId) {
        clearTimeout(listSearchTimers[sectionId]);
        listSearchTimers[sectionId] = setTimeout(async () => {
            listLoading[sectionId] = true;
            try {
                const res = await appService.getPublicAppListSection(
                    token,
                    sectionId,
                    1,
                    15,
                    listSearch[sectionId] || "",
                );

                listData[sectionId] = res?.data || emptyPage();
            } catch (err) {
                alertStore.showError(extractErrorMessage(err));
            } finally {
                listLoading[sectionId] = false;
            }
        }, 300);
    }

    function filteredListRows(sectionId) {
        return listData[sectionId]?.rows || [];
    }

    function formatListCell(val) {
        if (val === null || val === undefined) return "";
        if (typeof val === "object" && !Array.isArray(val)) {
            // User object {name, lastname, photo}
            if (val.name !== undefined) return [val.name, val.lastname].filter(Boolean).join(" ");
            // Status/linked object {name, color}
            if (val.name) return val.name;

            return JSON.stringify(val);
        }

        if (Array.isArray(val)) {
            return val
                .map((v) => (typeof v === "object" && v?.name ? v.name : String(v)))
                .join(", ");
        }

        return String(val);
    }

    return {
        listData,
        listSearch,
        listLoading,
        loadListSection,
        loadMoreList,
        onListSearch,
        filteredListRows,
        formatListCell,
    };
}
