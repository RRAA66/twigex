// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

import { beforeEach, describe, expect, it, vi } from "vitest";
import { appRowsLoader } from "@/composables/projects/appRowsLoader";
import appService from "@/services/appService";

vi.mock("@/services/appService", () => ({
    default: { getPublicLinkedItems: vi.fn() },
}));

const rows = [
    { id: "r1", name: "Nordic Retail", city: "Riga" },
    { id: "r2", name: "Acme" },
];

describe("appRowsLoader", () => {
    beforeEach(() => vi.clearAllMocks());

    it("asks the app link for a page of the table's rows", async () => {
        appService.getPublicLinkedItems.mockResolvedValue({ data: { items: rows, total: 2 } });

        const page = await appRowsLoader("tok", "t-clients")({ page: 2, limit: 50, search: "no" });

        expect(appService.getPublicLinkedItems).toHaveBeenCalledWith(
            "tok",
            "t-clients",
            "no",
            2,
            50,
        );
        expect(page.items).toEqual(rows);
    });

    it("tells from the total whether another page follows", async () => {
        appService.getPublicLinkedItems.mockResolvedValue({ data: { items: rows, total: 3 } });

        const loader = appRowsLoader("tok", "t-clients");

        expect((await loader({ page: 1, limit: 2 })).has_more).toBe(true);
        expect((await loader({ page: 2, limit: 2 })).has_more).toBe(false);
    });

    it("keeps only the options it is given, when given some", async () => {
        appService.getPublicLinkedItems.mockResolvedValue({ data: { items: rows, total: 2 } });

        expect((await appRowsLoader("tok", "t", ["r2"])({ page: 1, limit: 50 })).items).toEqual([
            rows[1],
        ]);
        expect((await appRowsLoader("tok", "t", [])({ page: 1, limit: 50 })).items).toEqual([]);
    });

    it("answers no rows when the link sends none", async () => {
        appService.getPublicLinkedItems.mockResolvedValue({ data: {} });

        expect(await appRowsLoader("tok", "t")({ page: 1, limit: 50 })).toEqual({
            items: [],
            has_more: false,
        });
    });
});
