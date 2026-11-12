// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

import { ref } from "vue";
import { useRouter } from "vue-router";
import { t } from "@/i18n/index.js";
import appService from "@/services/appService";
import { useAlertStore } from "@/store/alerts";
import { extractErrorMessage } from "@/utils/errors";

export function useCreateApp() {
    const router = useRouter();
    const alertStore = useAlertStore();

    const creating = ref(false);

    async function createApp(workspaceId) {
        if (creating.value) return;

        creating.value = true;
        try {
            const { data } = await appService.createWorkspaceApp(workspaceId, {
                name: t.value("projects.app_builder.untitled"),
                description: "",
                requires_login: false,
                accent_color: "#4F46E5",
                sections: [],
            });

            router.push({ name: "app-builder", params: { id: workspaceId, appId: data.id } });
        } catch (err) {
            alertStore.showError(extractErrorMessage(err));
        } finally {
            creating.value = false;
        }
    }

    return { creating, createApp };
}
