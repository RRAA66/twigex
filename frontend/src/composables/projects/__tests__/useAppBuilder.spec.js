// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

import { beforeEach, describe, expect, it, vi } from "vitest";
import { flushPromises } from "@vue/test-utils";
import { createPinia, setActivePinia } from "pinia";
import { computed, ref } from "vue";
import { useAppBuilder } from "@/composables/projects/useAppBuilder";
import appService from "@/services/appService";
import { useAlertStore } from "@/store/alerts";

vi.mock("@/services/appService", () => ({
    default: {
        getWorkspaceApp: vi.fn(),
        getAllTablesForUser: vi.fn().mockResolvedValue({ data: [] }),
        updateWorkspaceApp: vi.fn(),
    },
}));
vi.mock("@/services/workspaceService", () => ({
    default: { searchWorkspaceMembers: vi.fn().mockResolvedValue({ data: [] }) },
}));

function deferred() {
    let resolve;
    const promise = new Promise((r) => {
        resolve = r;
    });

    return { promise, resolve };
}

function app(id, name) {
    return { id, name, sections: [] };
}

function setup(appId = "a1") {
    const id = ref(appId);
    const builder = useAppBuilder(
        ref("ws"),
        id,
        computed(() => 0),
    );

    return { id, builder };
}

describe("useAppBuilder", () => {
    beforeEach(() => {
        vi.clearAllMocks();
        setActivePinia(createPinia());
    });

    it("keeps the app the route moved to when an earlier load answers late", async () => {
        const first = deferred();
        const second = deferred();

        appService.getWorkspaceApp.mockReturnValueOnce(first.promise);
        appService.getWorkspaceApp.mockReturnValueOnce(second.promise);

        const { id, builder } = setup();

        id.value = "a2";
        await flushPromises();

        second.resolve({ data: app("a2", "Second") });
        await flushPromises();
        first.resolve({ data: app("a1", "First") });
        await flushPromises();

        expect(builder.currentApp.value.name).toBe("Second");
        expect(builder.status.value).toBe("ready");
    });

    it("ignores a late failure of an earlier load", async () => {
        const first = deferred();

        appService.getWorkspaceApp.mockReturnValueOnce(
            first.promise.then(() => Promise.reject({})),
        );
        appService.getWorkspaceApp.mockResolvedValueOnce({ data: app("a2", "Second") });

        const { id, builder } = setup();

        id.value = "a2";
        await flushPromises();
        first.resolve();
        await flushPromises();

        expect(builder.status.value).toBe("ready");
        expect(useAlertStore().show).toBeFalsy();
    });

    it.each([
        [403, "forbidden"],
        [404, "not_found"],
        [500, "failed"],
    ])("turns a %i into the %s state", async (code, status) => {
        appService.getWorkspaceApp.mockRejectedValue({ response: { status: code } });

        const { builder } = setup();

        await flushPromises();

        expect(builder.status.value).toBe(status);
        expect(Boolean(useAlertStore().show)).toBe(status === "failed");
    });

    it("does not save before the app has loaded", async () => {
        appService.getWorkspaceApp.mockReturnValue(new Promise(() => {}));

        const { builder } = setup();

        await builder.saveApp();

        expect(appService.updateWorkspaceApp).not.toHaveBeenCalled();
    });
});
