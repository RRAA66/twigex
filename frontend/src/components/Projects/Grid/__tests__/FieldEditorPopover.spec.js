// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

import { beforeEach, describe, expect, it, vi } from "vitest";
import { flushPromises, mount } from "@vue/test-utils";
import { createPinia, setActivePinia } from "pinia";
import { createMemoryHistory, createRouter } from "vue-router";
import FieldEditorPopover from "@/components/Projects/Grid/FieldEditorPopover.vue";
import workspaceService from "@/services/workspaceService";
import { useAlertStore } from "@/store/alerts";

vi.mock("@/services/workspaceService", () => ({
    default: {
        getWorkspaceNav: vi.fn(),
        updateFieldFormula: vi.fn(),
        updateDisplayName: vi.fn(),
    },
}));

const target = { id: "t2", name: "clients", single_select: false, parent_table_id: "" };
const junction = { id: "j1", name: "j", single_select: false, parent_table_id: "t2" };
const linkField = {
    name: "client",
    display_name: "Client",
    header_usage: "link",
    linked_id: "j1",
};
const qty = { name: "qty", display_name: "Qty", header_usage: "number" };

async function mountPopover() {
    const pinia = createPinia();

    setActivePinia(pinia);

    const Stub = { template: "<div />" };
    const router = createRouter({
        history: createMemoryHistory(),
        routes: [{ path: "/p/:id/grid/:tid", name: "grid-view", component: Stub }],
    });

    await router.push("/p/ws/grid/t1");

    return mount(FieldEditorPopover, {
        props: { tableId: "t1", tableHeaders: [qty, linkField], canManageFields: true },
        global: { plugins: [pinia, router] },
        attachTo: document.body,
    });
}

async function edit(w, field) {
    await w.vm.edit(field, document.body);
    await flushPromises();
}

function bodyButton(label) {
    return [...document.body.querySelectorAll("button")].find(
        (b) => b.textContent.trim() === label,
    );
}

describe("FieldEditorPopover", () => {
    beforeEach(() => {
        vi.clearAllMocks();
        vi.stubGlobal(
            "ResizeObserver",
            class {
                observe() {}
                unobserve() {}
                disconnect() {}
            },
        );
        document.body.innerHTML = "";
        workspaceService.getWorkspaceNav.mockResolvedValue({
            data: { tables: [target, junction], children: [] },
        });
    });

    it("refuses to save an advanced formula that does not parse", async () => {
        const w = await mountPopover();
        const showError = vi.spyOn(useAlertStore(), "showError");

        await edit(w, {
            name: "total",
            display_name: "Total",
            header_usage: "calculations",
            formula: { type: "expression", source: "[Qty] *" },
        });
        bodyButton("Save").click();
        await flushPromises();

        expect(workspaceService.updateFieldFormula).not.toHaveBeenCalled();
        expect(showError).toHaveBeenCalled();
        w.unmount();
    });
});
