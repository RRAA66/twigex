// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

import { beforeEach, describe, expect, it, vi } from "vitest";
import { createPinia, setActivePinia } from "pinia";

vi.mock("@/utils/utils", async (importOriginal) => {
    const original = await importOriginal();

    return { ...original, hasSessionCookie: () => true };
});

const nav = vi.fn();

vi.mock("@/services/workspaceService", () => ({
    default: { getWorkspaceNav: (id) => nav(id) },
}));
vi.mock("@/services/settingsService", () => ({
    default: { getLicense: () => Promise.resolve({ data: {} }) },
}));

import router from "@/router";
import { useAlertStore } from "@/store/alerts";

const GONE = "The workspace does not exist or has been deleted.";

const notFound = () =>
    Promise.reject({ response: { status: 404, data: { error: GONE } }, message: "404" });

describe("opening a link into a deleted workspace", () => {
    beforeEach(async () => {
        setActivePinia(createPinia());
        nav.mockReset();
        nav.mockResolvedValue({ data: { id: "w1" } });
        await router.push("/profile");
    });

    it("shows the message and goes to Projects home instead of the table", async () => {
        nav.mockImplementation(notFound);

        await router.push({ name: "grid-view", params: { id: "w1", tid: "t1", fid: "v1" } });

        expect(router.currentRoute.value.name).toBe("projects-home");
        expect(useAlertStore().$state).toMatchObject({ message: GONE });
    });

    it("does the same for a task link", async () => {
        nav.mockImplementation(notFound);

        await router.push({
            name: "grid-view",
            params: { id: "w1", tid: "t1", fid: "v1" },
            query: { task: "k1" },
        });

        expect(router.currentRoute.value.name).toBe("projects-home");
        expect(useAlertStore().$state).toMatchObject({ message: GONE });
    });

    it("opens a live workspace's table", async () => {
        await router.push({ name: "grid-view", params: { id: "w1", tid: "t1", fid: "v1" } });

        expect(router.currentRoute.value.name).toBe("grid-view");
        expect(useAlertStore().$state.message).not.toBe(GONE);
    });

    it("lets the page report other failures", async () => {
        nav.mockRejectedValue({ response: { status: 500, data: {} }, message: "500" });

        await router.push({ name: "grid-view", params: { id: "w1", tid: "t1", fid: "v1" } });

        expect(router.currentRoute.value.name).toBe("grid-view");
    });

    it("checks once when moving between pages of the same workspace", async () => {
        await router.push({ name: "grid-view", params: { id: "w1", tid: "t1", fid: "v1" } });
        await router.push({ name: "kanban-view", params: { id: "w1", tid: "t2", fid: "v2" } });

        expect(nav).toHaveBeenCalledTimes(1);
    });
});
