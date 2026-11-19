// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

import { ref, watch } from "vue";
import appService from "@/services/appService";
import { useAlertStore } from "@/store/alerts";
import { extractErrorMessage } from "@/utils/errors";

export function useAppList(workspaceId) {
    const alertStore = useAlertStore();

    const apps = ref([]);
    const loading = ref(false);
    const forbidden = ref(false);

    let loadRequest = 0;

    async function loadApps() {
        const request = ++loadRequest;

        loading.value = true;
        try {
            const { data } = await appService.getWorkspaceApps(workspaceId.value);

            if (request !== loadRequest) return;

            apps.value = data || [];
            forbidden.value = false;
        } catch (err) {
            if (request !== loadRequest) return;

            forbidden.value = err?.response?.status === 403;
            if (!forbidden.value) alertStore.showError(extractErrorMessage(err));
        } finally {
            if (request === loadRequest) loading.value = false;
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
