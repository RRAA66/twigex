// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

import { onUnmounted, ref, toValue, watch } from "vue";
import { close, initialize, onProjectChange } from "@/js/websocket";
import appService from "@/services/appService";
import { useAlertStore } from "@/store/alerts";
import { extractErrorMessage } from "@/utils/errors";
import { useLatestRequest } from "@/composables/useLatestRequest";

const STATUS_BY_HTTP = {
    // The API's 401 handler already sends the user to the login page and back.
    401: "login",
    403: "forbidden",
    404: "not_found",
};

// live opens the app's websocket and closes it on unmount, so only a page
// outside the app shell, which has no connection of its own, may pass it.
// draft draws an app being built instead of loading token's.
export function usePublicApp(token, { live = false, draft = null } = {}) {
    const alertStore = useAlertStore();

    const status = ref("loading");
    const loadError = ref("");
    const app = ref(null);
    const configChanged = ref(false);
    const request = useLatestRequest();

    function failLoad(error) {
        status.value = STATUS_BY_HTTP[error?.response?.status] || "failed";
        loadError.value = extractErrorMessage(error);
    }

    async function load() {
        const current = request.start();

        status.value = "loading";
        try {
            const { data } = await appService.getPublicApp(toValue(token));

            if (!current.isCurrent()) return;

            app.value = data;
            status.value = "ready";
        } catch (error) {
            if (current.isCurrent()) failLoad(error);
        }
    }

    // The event names the workspace, not the app, so only a newer save of
    // this app is a change worth telling the user about.
    async function reloadChanged() {
        const current = request.start();
        const shownSave = app.value?.updated_at;

        try {
            const { data } = await appService.getPublicApp(toValue(token));

            if (!current.isCurrent()) return;

            app.value = data;
            if (data.updated_at !== shownSave) configChanged.value = true;
        } catch (error) {
            if (!current.isCurrent()) return;

            if (STATUS_BY_HTTP[error?.response?.status]) failLoad(error);
            else alertStore.showError(extractErrorMessage(error));
        }
    }

    if (live) {
        initialize({ chat: false });
        const stopProjectChange = onProjectChange((change) => {
            if (
                change.type === "APP_CONFIG_CHANGED" &&
                change.workspace_id === app.value?.workspace_id
            ) {
                reloadChanged();
            }
        });

        onUnmounted(() => {
            stopProjectChange();
            close();
        });
    }

    if (draft) {
        watch(
            () => toValue(draft),
            (built) => {
                app.value = built;
                status.value = "ready";
            },
            { immediate: true },
        );
    } else {
        load();
    }

    return { status, loadError, app, configChanged, load };
}
