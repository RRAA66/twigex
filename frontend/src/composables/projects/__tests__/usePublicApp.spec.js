// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

import { beforeEach, describe, expect, it, vi } from "vitest";
import { defineComponent, nextTick, ref } from "vue";
import { flushPromises, mount } from "@vue/test-utils";
import { createPinia, setActivePinia } from "pinia";
import { close, initialize } from "@/js/websocket";
import appService from "@/services/appService";
import { useAlertStore } from "@/store/alerts";
import { usePublicApp } from "../usePublicApp";

let deliver;

vi.mock("@/js/websocket", () => ({
    initialize: vi.fn(),
    close: vi.fn(),
    onProjectChange: (listener) => {
        deliver = listener;

        return () => {};
    },
}));

vi.mock("@/services/appService", () => ({
    default: { getPublicApp: vi.fn() },
}));

const app = { id: "a1", name: "Invoice", workspace_id: "w1", sections: [] };

function httpError(status, error = "Nope") {
    return Object.assign(new Error(error), { response: { status, data: { error } } });
}

function deferred() {
    let resolve;
    const promise = new Promise((r) => (resolve = r));

    return { promise, resolve };
}

async function setup(options) {
    setActivePinia(createPinia());

    let state;
    const Host = defineComponent({
        setup() {
            state = usePublicApp("tok", options);

            return {};
        },
        template: "<div/>",
    });
    const wrapper = mount(Host);

    await flushPromises();

    return { state, wrapper };
}

describe("usePublicApp", () => {
    beforeEach(() => {
        vi.clearAllMocks();
        appService.getPublicApp.mockResolvedValue({ data: app });
    });

    it("loads the app by its link", async () => {
        const { state } = await setup();

        expect(appService.getPublicApp).toHaveBeenCalledWith("tok");
        expect(state.status.value).toBe("ready");
        expect(state.app.value.name).toBe("Invoice");
    });

    it.each([
        [401, "login"],
        [403, "forbidden"],
        [404, "not_found"],
        [500, "failed"],
    ])("shows a %i as %s", async (code, status) => {
        appService.getPublicApp.mockRejectedValue(httpError(code));

        const { state } = await setup();

        expect(state.status.value).toBe(status);
        expect(state.loadError.value).toBe("Nope");
    });

    it("draws an app being built and follows its changes without loading", async () => {
        const draft = ref({ ...app, name: "Draft" });
        const { state } = await setup({ draft: () => draft.value });

        expect(appService.getPublicApp).not.toHaveBeenCalled();
        expect(state.app.value.name).toBe("Draft");

        draft.value = { ...app, name: "Renamed" };
        await nextTick();

        expect(state.app.value.name).toBe("Renamed");
    });

    it("keeps the newest answer when a retry overtakes the first load", async () => {
        const first = deferred();

        appService.getPublicApp.mockReturnValueOnce(first.promise);
        const { state } = await setup();

        appService.getPublicApp.mockResolvedValueOnce({ data: { ...app, name: "Newer" } });
        await state.load();
        first.resolve({ data: { ...app, name: "Older" } });
        await flushPromises();

        expect(state.app.value.name).toBe("Newer");
    });

    describe("live", () => {
        it("connects while mounted", async () => {
            const { wrapper } = await setup({ live: true });

            expect(initialize).toHaveBeenCalledWith({ chat: false });
            wrapper.unmount();
            expect(close).toHaveBeenCalled();
        });

        it("reloads when its workspace's apps change, and says so", async () => {
            const { state } = await setup({ live: true });

            appService.getPublicApp.mockResolvedValueOnce({
                data: { ...app, name: "Changed", updated_at: 2 },
            });
            deliver({ type: "APP_CONFIG_CHANGED", workspace_id: "w1" });
            await flushPromises();

            expect(state.app.value.name).toBe("Changed");
            expect(state.configChanged.value).toBe(true);
        });

        it("says nothing when another app of its workspace changed", async () => {
            const { state } = await setup({ live: true });

            appService.getPublicApp.mockResolvedValueOnce({ data: app });
            deliver({ type: "APP_CONFIG_CHANGED", workspace_id: "w1" });
            await flushPromises();

            expect(state.configChanged.value).toBe(false);
        });

        it("ignores other workspaces and other changes", async () => {
            await setup({ live: true });

            deliver({ type: "APP_CONFIG_CHANGED", workspace_id: "w2" });
            deliver({ type: "FORM_CONFIG_CHANGED", workspace_id: "w1" });
            await flushPromises();

            expect(appService.getPublicApp).toHaveBeenCalledTimes(1);
        });

        it("keeps the last of two reloads that come back out of order", async () => {
            const { state } = await setup({ live: true });
            const slow = deferred();

            appService.getPublicApp
                .mockReturnValueOnce(slow.promise)
                .mockResolvedValueOnce({ data: { ...app, name: "Second" } });
            deliver({ type: "APP_CONFIG_CHANGED", workspace_id: "w1" });
            deliver({ type: "APP_CONFIG_CHANGED", workspace_id: "w1" });
            await flushPromises();
            slow.resolve({ data: { ...app, name: "First" } });
            await flushPromises();

            expect(state.app.value.name).toBe("Second");
        });

        it("tells the user when a reload fails for another reason", async () => {
            const { state } = await setup({ live: true });
            const alerts = useAlertStore();
            const showError = vi.spyOn(alerts, "showError");

            appService.getPublicApp.mockRejectedValueOnce(httpError(500, "Down"));
            deliver({ type: "APP_CONFIG_CHANGED", workspace_id: "w1" });
            await flushPromises();

            expect(showError).toHaveBeenCalledWith("Down");
            expect(state.status.value).toBe("ready");
        });

        it("shows the lock once access is taken away", async () => {
            const { state } = await setup({ live: true });

            appService.getPublicApp.mockRejectedValueOnce(httpError(403));
            deliver({ type: "APP_CONFIG_CHANGED", workspace_id: "w1" });
            await flushPromises();

            expect(state.status.value).toBe("forbidden");
        });
    });
});
