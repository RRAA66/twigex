// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

import { onMounted } from "vue";
import { setLocale } from "@/i18n/index.js";
import { languages } from "@/i18n/languages.js";
import userService from "@/services/userService";
import { useUserStore } from "@/store/user";

// A public page is outside MainLayout, which is what sets the user's language.
export function usePublicPageLanguage() {
    const userStore = useUserStore();

    async function applyLanguage() {
        try {
            const { data } = await userService.preferences();

            userStore.setPreferences(data);
        } catch {
            // Without the user's choice the browser's language is the best guess.
        }

        const browser = (navigator.language || "").split("-")[0];
        const locale = userStore.getLanguage || (languages[browser] ? browser : "");

        if (locale) await setLocale(locale);
    }

    onMounted(applyLanguage);
}
