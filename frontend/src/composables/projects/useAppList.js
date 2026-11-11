// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

import { ref, watch } from "vue";
import { useRouter } from "vue-router";
import { t } from "@/i18n/index.js";
import appService from "@/services/appService";
import { useAlertStore } from "@/store/alerts";
import { extractErrorMessage } from "@/utils/errors";

export function useAppList(workspaceId) {
    const router = useRouter();
    const alertStore = useAlertStore();

    const apps = ref([]);
    const loading = ref(false);

    let loadRequest = 0;

    async function loadApps() {
        const request = ++loadRequest;

        loading.value = true;
        try {
            const { data } = await appService.getWorkspaceApps(workspaceId.value);

            if (request !== loadRequest) return;

            apps.value = data || [];
        } catch (err) {
            if (request !== loadRequest) return;

            alertStore.showError(extractErrorMessage(err));
        } finally {
            if (request === loadRequest) loading.value = false;
        }
    }

    async function createApp() {
        try {
            const { data } = await appService.createWorkspaceApp(workspaceId.value, {
                name: t.value("projects.app_builder.untitled"),
                description: "",
                requires_login: false,
                accent_color: "#4F46E5",
                sections: [],
            });

            router.push({
                name: "app-builder",
                params: { id: workspaceId.value, appId: data.id },
            });
        } catch (err) {
            alertStore.showError(extractErrorMessage(err));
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

    return { apps, loading, createApp, deleteApp };
}
