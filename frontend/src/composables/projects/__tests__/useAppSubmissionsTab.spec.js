// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

import { beforeEach, describe, expect, it, vi } from "vitest";
import { nextTick, ref } from "vue";
import { flushPromises } from "@vue/test-utils";
import { createPinia, setActivePinia } from "pinia";
import { useAppSubmissionsTab } from "@/composables/projects/useAppSubmissionsTab";
import appService from "@/services/appService";

vi.mock("@/services/appService", () => ({
    default: { getAppSessions: vi.fn(), getSessionDetail: vi.fn() },
}));

function deferred() {
    let resolve;
    const promise = new Promise((r) => (resolve = r));

    return { promise, resolve };
}

function sessionsOf(...ids) {
    return { data: { sessions: ids.map((id) => ({ id })), total: 120 } };
}

function setup() {
    setActivePinia(createPinia());

    return useAppSubmissionsTab(ref("w1"), ref("a1"), ref({ sections: [] }));
}

describe("useAppSubmissionsTab", () => {
    beforeEach(() => {
        vi.clearAllMocks();
        appService.getAppSessions.mockResolvedValue(sessionsOf("s1"));
    });

    it("asks for a page by limit and offset", async () => {
        const tab = setup();

        tab.goToSessionPage(3);
        await flushPromises();

        expect(appService.getAppSessions).toHaveBeenCalledWith("w1", "a1", {
            limit: 50,
            offset: 100,
        });
        expect(tab.sessionPage.value).toBe(3);
        expect(tab.sessionsTotal.value).toBe(120);
    });

    it("filters from the first page between the start of one local day and the end of another", async () => {
        vi.stubEnv("TZ", "Europe/Riga");

        const tab = setup();

        tab.goToSessionPage(2);
        await flushPromises();
        tab.sessionDateFrom.value = "2026-11-01";
        tab.sessionDateTo.value = "2026-11-02";
        await nextTick();
        await flushPromises();

        vi.unstubAllEnvs();

        const from = Date.UTC(2026, 10, 1) / 1000 - 2 * 3600;
        const to = Date.UTC(2026, 10, 2, 23, 59, 59) / 1000 - 2 * 3600;

        expect(appService.getAppSessions).toHaveBeenLastCalledWith("w1", "a1", {
            limit: 50,
            offset: 0,
            date_from: from,
            date_to: to,
        });
        expect(tab.sessionPage.value).toBe(1);
    });

    it("keeps the page asked for last when an earlier one answers late", async () => {
        const tab = setup();
        const slow = deferred();

        appService.getAppSessions
            .mockReturnValueOnce(slow.promise)
            .mockResolvedValueOnce(sessionsOf("page-3"));
        tab.goToSessionPage(2);
        tab.goToSessionPage(3);
        await flushPromises();
        slow.resolve(sessionsOf("page-2"));
        await flushPromises();

        expect(tab.sessions.value.map((s) => s.id)).toEqual(["page-3"]);
        expect(tab.sessionsLoading.value).toBe(false);
    });

    it("keeps the filtered list when the unfiltered one answers late", async () => {
        const tab = setup();
        const slow = deferred();

        appService.getAppSessions
            .mockReturnValueOnce(slow.promise)
            .mockResolvedValueOnce(sessionsOf("filtered"));
        tab.loadSessions();
        tab.sessionDateFrom.value = "2026-11-01";
        await nextTick();
        await flushPromises();
        slow.resolve(sessionsOf("all"));
        await flushPromises();

        expect(tab.sessions.value.map((s) => s.id)).toEqual(["filtered"]);
    });

    it("shows the detail of the row opened last", async () => {
        const tab = setup();
        const slow = deferred();

        appService.getSessionDetail
            .mockReturnValueOnce(slow.promise)
            .mockResolvedValueOnce({ data: { session_id: "s2", sections: [] } });
        tab.toggleSessionDetail("s1");
        tab.toggleSessionDetail("s2");
        await flushPromises();
        slow.resolve({ data: { session_id: "s1", sections: [] } });
        await flushPromises();

        expect(tab.expandedSession.value).toBe("s2");
        expect(tab.sessionDetail.value.session_id).toBe("s2");
        expect(tab.sessionDetailLoading.value).toBe(false);
    });

    it("drops a detail that answers after its row was closed", async () => {
        const tab = setup();
        const slow = deferred();

        appService.getSessionDetail.mockReturnValueOnce(slow.promise);
        tab.toggleSessionDetail("s1");
        tab.toggleSessionDetail("s1");
        slow.resolve({ data: { session_id: "s1", sections: [] } });
        await flushPromises();

        expect(tab.expandedSession.value).toBe(null);
        expect(tab.sessionDetail.value).toBe(null);
    });

    it("links the export to the app's sessions", () => {
        const url = new URL(setup().exportUrl.value, "http://x");

        expect(url.pathname).toBe("/api/workspaces/w1/apps/a1/sessions/export");
        expect(url.searchParams.get("clock")).toBe("24h");
        expect(url.searchParams.get("tz")).toBeTruthy();
    });

    it("exports only the days the list is filtered to", () => {
        const tab = setup();

        tab.sessionDateFrom.value = "2026-11-01";

        const from = Math.floor(new Date("2026-11-01T00:00:00").getTime() / 1000);

        expect(new URL(tab.exportUrl.value, "http://x").searchParams.get("date_from")).toBe(
            String(from),
        );
    });
});
