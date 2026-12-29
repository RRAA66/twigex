// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

import { describe, it, expect, beforeEach } from "vitest";
import { setActivePinia, createPinia } from "pinia";
import { useSettingsStore } from "@/store/settings";

beforeEach(() => {
    setActivePinia(createPinia());
});

describe("isFeatureEnabled", () => {
    it("is on when the server sends the flag as on", () => {
        const settingsStore = useSettingsStore();

        settingsStore.setConfig({ FeatureFlags: { KnowledgeGraph: true } });

        expect(settingsStore.isFeatureEnabled("KnowledgeGraph")).toBe(true);
    });

    it("is off when the server sends the flag as off", () => {
        const settingsStore = useSettingsStore();

        settingsStore.setConfig({ FeatureFlags: { KnowledgeGraph: false } });

        expect(settingsStore.isFeatureEnabled("KnowledgeGraph")).toBe(false);
    });

    it("is off before the config has loaded", () => {
        const settingsStore = useSettingsStore();

        expect(settingsStore.isFeatureEnabled("KnowledgeGraph")).toBe(false);
    });

    it("is off for anonymous users, who get no flags", () => {
        const settingsStore = useSettingsStore();

        settingsStore.setConfig({ DefaultLocale: "en" });

        expect(settingsStore.isFeatureEnabled("KnowledgeGraph")).toBe(false);
    });

    it("says what the user may do with agents", () => {
        const settingsStore = useSettingsStore();

        settingsStore.setConfig({ AgentAccess: { can_use: true, can_create: false } });

        expect(settingsStore.canUseAgents).toBe(true);
        expect(settingsStore.canCreateAgents).toBe(false);
    });

    it("allows nothing with agents before the config has loaded", () => {
        const settingsStore = useSettingsStore();

        expect(settingsStore.canUseAgents).toBe(false);
        expect(settingsStore.canCreateAgents).toBe(false);
    });
});

describe("isAppBuilderAvailable", () => {
    const setUp = ({ flag = true, module = true, license = true } = {}) => {
        const settingsStore = useSettingsStore();

        settingsStore.setConfig({
            FeatureFlags: { AppBuilder: flag },
            EnterpriseModule: module,
        });
        settingsStore.setLicense({ workspace_roles: license });

        return settingsStore;
    };

    it("is on with the flag, the licence and the enterprise module", () => {
        expect(setUp().isAppBuilderAvailable).toBe(true);
    });

    it("is off without the flag", () => {
        expect(setUp({ flag: false }).isAppBuilderAvailable).toBe(false);
    });

    it("is off without workspace roles in the licence", () => {
        expect(setUp({ license: false }).isAppBuilderAvailable).toBe(false);
    });

    it("is off in a build without the enterprise module", () => {
        expect(setUp({ module: false }).isAppBuilderAvailable).toBe(false);
    });
});

describe("isAutomationsAvailable", () => {
    it("is on with the flag", () => {
        const settingsStore = useSettingsStore();

        settingsStore.setConfig({ FeatureFlags: { Automations: true } });

        expect(settingsStore.isAutomationsAvailable).toBe(true);
    });

    it("is off without the flag", () => {
        const settingsStore = useSettingsStore();

        settingsStore.setConfig({ FeatureFlags: { Automations: false } });

        expect(settingsStore.isAutomationsAvailable).toBe(false);
    });

    it("is off before the config has loaded", () => {
        expect(useSettingsStore().isAutomationsAvailable).toBe(false);
    });
});
