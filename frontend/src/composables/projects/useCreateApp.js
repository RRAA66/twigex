// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

import { useRouter } from "vue-router";
import { NEW_APP_ID } from "@/composables/projects/useAppBuilder";

export function useCreateApp() {
    const router = useRouter();

    function createApp(workspaceId) {
        router.push({ name: "app-builder", params: { id: workspaceId, appId: NEW_APP_ID } });
    }

    return { createApp };
}
