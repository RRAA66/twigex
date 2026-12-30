// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

import { ref, watch } from "vue";
import appService from "@/services/appService";
import { useAlertStore } from "@/store/alerts";
import { extractErrorMessage } from "@/utils/errors";
import { useLatestRequest } from "@/composables/useLatestRequest";

export function useAppList(workspaceId) {
    const alertStore = useAlertStore();

    const apps = ref([]);
    const loading = ref(false);
    const forbidden = ref(false);

    const loadRequest = useLatestRequest();

    async function loadApps() {
        const request = loadRequest.start();

        loading.value = true;
        try {
            const { data } = await appService.getWorkspaceApps(workspaceId.value);

            if (!request.isCurrent()) return;

            apps.value = data || [];
            forbidden.value = false;
        } catch (err) {
            if (!request.isCurrent()) return;

            forbidden.value = err?.response?.status === 403;
            if (!forbidden.value) alertStore.showError(extractErrorMessage(err));
        } finally {
            if (request.isCurrent()) loading.value = false;
        }
    }

    async function deleteApp(id) {
        try {
            await appService.deleteWorkspaceApp(workspaceId.value, id);
            apps.value = apps.value.filter((a) => a.id !== id);
        } catch (err) {
            alertStore.showError(extractErrorMessage(err));
        }
    }

    watch(
        workspaceId,
        (id) => {
            if (id) loadApps();
        },
        { immediate: true },
    );

    return { apps, loading, forbidden, deleteApp };
}
