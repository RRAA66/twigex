// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

import { beforeEach, describe, expect, it, vi } from "vitest";
import { nextTick, ref } from "vue";
import { flushPromises } from "@vue/test-utils";
import { createPinia, setActivePinia } from "pinia";
import appService from "@/services/appService";
import { useAlertStore } from "@/store/alerts";
import { useAppList } from "../useAppList";

vi.mock("@/services/appService", () => ({
    default: { getWorkspaceApps: vi.fn(), deleteWorkspaceApp: vi.fn() },
}));

function deferred() {
    let resolve;
    let reject;
    const promise = new Promise((res, rej) => {
        resolve = res;
        reject = rej;
    });

    return { promise, resolve, reject };
}

describe("useAppList", () => {
    beforeEach(() => {
        vi.clearAllMocks();
        setActivePinia(createPinia());
    });

    it("keeps the apps of the workspace opened last when an earlier one answers late", async () => {
        const first = deferred();
        const second = deferred();

        appService.getWorkspaceApps.mockReturnValueOnce(first.promise);
        appService.getWorkspaceApps.mockReturnValueOnce(second.promise);

        const workspaceId = ref("w1");
        const list = useAppList(workspaceId);

        workspaceId.value = "w2";
        await nextTick();

        second.resolve({ data: [{ id: "b" }] });
        await flushPromises();
        expect(list.loading.value).toBe(false);

        first.resolve({ data: [{ id: "a" }] });
        await flushPromises();

        expect(list.apps.value).toEqual([{ id: "b" }]);
        expect(list.loading.value).toBe(false);
    });

    it("says nothing about a failed earlier load that answers late", async () => {
        const first = deferred();

        appService.getWorkspaceApps.mockReturnValueOnce(first.promise);
        appService.getWorkspaceApps.mockResolvedValueOnce({ data: [{ id: "b" }] });

        const workspaceId = ref("w1");
        const list = useAppList(workspaceId);
        const alerts = useAlertStore();
        const showError = vi.spyOn(alerts, "showError");

        workspaceId.value = "w2";
        await nextTick();
        await flushPromises();

        first.reject(Object.assign(new Error("Nope"), { response: { status: 403 } }));
        await flushPromises();

        expect(list.apps.value).toEqual([{ id: "b" }]);
        expect(list.forbidden.value).toBe(false);
        expect(showError).not.toHaveBeenCalled();
    });
});
