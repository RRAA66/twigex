// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

import { ref, toValue } from "vue";
import appService from "@/services/appService";
import { useAlertStore } from "@/store/alerts";
import { extractErrorMessage } from "@/utils/errors";
import { useLatestRequest } from "@/composables/useLatestRequest";

const PAGE_SIZE = 15;
const SEARCH_DELAY_MS = 300;

const emptyPage = () => ({ columns: [], rows: [], total: 0, page: 1, limit: PAGE_SIZE });

export function usePublicAppListSection(token, sectionId) {
    const alertStore = useAlertStore();

    const data = ref(null);
    const search = ref("");
    const loading = ref(false);
    const request = useLatestRequest();
    let searchTimer = null;

    async function fetchPage(page, limit) {
        const res = await appService.getPublicAppListSection(
            toValue(token),
            toValue(sectionId),
            page,
            limit,
            search.value,
        );

        return res?.data || emptyPage();
    }

    async function load() {
        const current = request.start();

        try {
            const page = await fetchPage(1, PAGE_SIZE);

            if (current.isCurrent()) data.value = page;
        } catch (err) {
            if (!current.isCurrent()) return;

            data.value = emptyPage();
            alertStore.showError(extractErrorMessage(err));
        }
    }

    async function loadMore() {
        const loaded = data.value;

        if (!loaded || loading.value) return;

        const current = request.start();

        loading.value = true;
        try {
            const next = await fetchPage((loaded.page || 1) + 1, loaded.limit || PAGE_SIZE);

            if (!current.isCurrent()) return;

            data.value = { ...next, rows: [...(loaded.rows || []), ...(next.rows || [])] };
        } catch (err) {
            if (current.isCurrent()) alertStore.showError(extractErrorMessage(err));
        } finally {
            if (current.isCurrent()) loading.value = false;
        }
    }

    function onSearch() {
        clearTimeout(searchTimer);
        searchTimer = setTimeout(async () => {
            const current = request.start();

            loading.value = true;
            try {
                const page = await fetchPage(1, PAGE_SIZE);

                if (current.isCurrent()) data.value = page;
            } catch (err) {
                if (current.isCurrent()) alertStore.showError(extractErrorMessage(err));
            } finally {
                if (current.isCurrent()) loading.value = false;
            }
        }, SEARCH_DELAY_MS);
    }

    function stop() {
        clearTimeout(searchTimer);
    }

    return { data, search, loading, load, loadMore, onSearch, stop };
}

export function formatListCell(val) {
    if (val === null || val === undefined) return "";
    if (typeof val === "object" && !Array.isArray(val)) {
        if (val.name !== undefined) return [val.name, val.lastname].filter(Boolean).join(" ");

        return JSON.stringify(val);
    }

    if (Array.isArray(val)) {
        return val.map((v) => (typeof v === "object" && v?.name ? v.name : String(v))).join(", ");
    }

    return String(val);
}
