// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { flushPromises } from "@vue/test-utils";
import { createPinia, setActivePinia } from "pinia";
import appService from "@/services/appService";
import { useAlertStore } from "@/store/alerts";
import { usePublicAppListSection } from "../usePublicAppListSection";

vi.mock("@/services/appService", () => ({
    default: { getPublicAppListSection: vi.fn() },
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

const page = (rows, n = 1) => ({ data: { columns: [], rows, total: 30, page: n, limit: 15 } });

describe("usePublicAppListSection", () => {
    beforeEach(() => {
        vi.clearAllMocks();
        vi.useFakeTimers();
        setActivePinia(createPinia());
    });

    afterEach(() => {
        vi.useRealTimers();
    });

    it("keeps the searched rows when the first load answers after the search", async () => {
        const first = deferred();

        appService.getPublicAppListSection.mockReturnValueOnce(first.promise);
        appService.getPublicAppListSection.mockResolvedValueOnce(page([{ id: "found" }]));

        const list = usePublicAppListSection("tok", "s1");

        list.load();
        list.search.value = "fo";
        list.onSearch();
        await vi.advanceTimersByTimeAsync(300);
        await flushPromises();

        first.resolve(page([{ id: "all" }]));
        await flushPromises();

        expect(list.data.value.rows).toEqual([{ id: "found" }]);
        expect(list.loading.value).toBe(false);
    });

    it("drops a next page that answers after a search started", async () => {
        appService.getPublicAppListSection.mockResolvedValueOnce(page([{ id: "a" }]));

        const list = usePublicAppListSection("tok", "s1");

        await list.load();

        const more = deferred();
        const searched = deferred();

        appService.getPublicAppListSection.mockReturnValueOnce(more.promise);
        appService.getPublicAppListSection.mockReturnValueOnce(searched.promise);

        list.loadMore();
        list.onSearch();
        await vi.advanceTimersByTimeAsync(300);

        more.resolve(page([{ id: "b" }], 2));
        await flushPromises();
        expect(list.data.value.rows).toEqual([{ id: "a" }]);
        expect(list.loading.value).toBe(true);

        searched.resolve(page([{ id: "c" }]));
        await flushPromises();
        expect(list.data.value.rows).toEqual([{ id: "c" }]);
        expect(list.loading.value).toBe(false);
    });

    it("says nothing about a failed load that a search overtook", async () => {
        const first = deferred();

        appService.getPublicAppListSection.mockReturnValueOnce(first.promise);
        appService.getPublicAppListSection.mockResolvedValueOnce(page([{ id: "found" }]));

        const list = usePublicAppListSection("tok", "s1");
        const showError = vi.spyOn(useAlertStore(), "showError");

        list.load();
        list.onSearch();
        await vi.advanceTimersByTimeAsync(300);
        await flushPromises();

        first.reject(new Error("Nope"));
        await flushPromises();

        expect(list.data.value.rows).toEqual([{ id: "found" }]);
        expect(showError).not.toHaveBeenCalled();
    });
});
