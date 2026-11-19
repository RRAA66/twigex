// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

import { afterEach, describe, expect, it, vi } from "vitest";
import { currentLocale, setLocale } from "@/i18n/index.js";

describe("setLocale", () => {
    afterEach(() => {
        vi.restoreAllMocks();
        currentLocale.value = "en";
    });

    it("keeps the default language for a user who has not chosen one", async () => {
        const error = vi.spyOn(console, "error").mockImplementation(() => {});

        await setLocale("lv");

        for (const missing of [null, undefined, ""]) {
            await setLocale(missing);
            expect(currentLocale.value).toBe("lv");
        }

        expect(error).not.toHaveBeenCalled();
    });
});
