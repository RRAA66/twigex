// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

import { describe, expect, it, vi } from "vitest";
import { flushPromises, mount } from "@vue/test-utils";
import { createPinia, setActivePinia } from "pinia";
import { createMemoryHistory, createRouter } from "vue-router";
import FullTaskNavigation from "@/components/Projects/Task/FullTaskNavigation.vue";
import ConfirmDialog from "@/components/ConfirmDialog.vue";
import DatePickerPopover from "@/components/Projects/Menu/DatePickerPopover.vue";
import workspaceService from "@/services/workspaceService";
import { useWorkspaceStore } from "@/store/workspaces";
import { useWorkspaceRolesStore } from "@/store/workspaceRoles";

vi.mock("@/services/workspaceService", () => {
    const updateTask = vi.fn(() => Promise.resolve({ data: {} }));

    return {
        default: new Proxy(
            {},
            {
                get: (_, name) =>
                    name === "updateTask" ? updateTask : () => new Promise(() => {}),
            },
        ),
    };
});

const header = (name) => ({
    name,
    display_name: name,
    header_usage: "text",
    header_type: "TEXT",
    linked_id: "",
});

async function mountTask(
    permissions,
    headers = [header("name"), header("notes")],
    item = { id: "r1", name: "A", notes: "kept", locked_fields: ["notes"] },
) {
    globalThis.ResizeObserver = class {
        observe() {}
        unobserve() {}
        disconnect() {}
    };

    const pinia = createPinia();

    setActivePinia(pinia);
    useWorkspaceRolesStore().setUser({ permissions });

    const store = useWorkspaceStore();

    store.setFullViewHeaders(headers);
    store.setSelectedItem(item);

    const router = createRouter({
        history: createMemoryHistory(),
        routes: [
            { path: "/p/:id/grid/:tid", name: "grid-view", component: { template: "<div/>" } },
        ],
    });

    await router.push("/p/ws/grid/t1");

    const w = mount(FullTaskNavigation, {
        global: { plugins: [pinia, router], stubs: { LinkedTableDialog: true } },
        attachTo: document.body,
    });

    await flushPromises();

    return w;
}

const notesButton = (w) => w.findAll("button").find((b) => b.text() === "kept");
const lockButton = (w) => w.find("button[title='This field is locked']");

describe("FullTaskNavigation locked fields", () => {
    it("shows the lock and opens no editor for a role that may not edit locked fields", async () => {
        const w = await mountTask(["update_task"]);

        expect(lockButton(w).exists()).toBe(true);
        expect(notesButton(w).attributes("disabled")).toBeDefined();

        await lockButton(w).trigger("click");

        expect(w.findComponent(ConfirmDialog).props("open")).toBe(false);
        w.unmount();
    });

    it("lets a role that may edit locked fields edit one anyway and saves it as an override", async () => {
        vi.useFakeTimers();
        const w = await mountTask(["update_task", "edit_locked_fields"]);

        await lockButton(w).trigger("click");

        const dialog = w
            .findAllComponents(ConfirmDialog)
            .find((d) => d.props("title") === "Edit a locked field?");

        expect(dialog.props("open")).toBe(true);

        dialog.vm.$emit("confirm");
        dialog.vm.$emit("after-leave");
        vi.runAllTimers();
        await flushPromises();

        const input = w.find("#task-field-1");

        await input.setValue("changed");
        await input.trigger("blur");
        await flushPromises();

        expect(workspaceService.updateTask).toHaveBeenCalledWith(
            expect.objectContaining({ field: "notes", value: "changed", override: true }),
        );
        vi.useRealTimers();
        w.unmount();
    });

    it("shows one lock on a kept date of a row an app locked", async () => {
        const w = await mountTask(
            ["update_task"],
            [
                header("name"),
                { ...header("due_date"), header_usage: "default_date", read_only: true },
            ],
            { id: "r1", name: "A", due_date: "2026-12-15", locked_fields: ["due_date"] },
        );

        expect(w.findAll("svg.text-red-400")).toHaveLength(1);
        w.unmount();
    });

    it("opens the date picker of a locked date once an edit of it is confirmed", async () => {
        vi.useFakeTimers();
        const w = await mountTask(
            ["update_task", "edit_locked_fields"],
            [header("name"), { ...header("when"), header_usage: "date", header_type: "DATE" }],
            { id: "r1", name: "A", when: null, locked_fields: ["when"] },
        );

        await lockButton(w).trigger("click");

        const dialog = w
            .findAllComponents(ConfirmDialog)
            .find((d) => d.props("title") === "Edit a locked field?");

        dialog.vm.$emit("confirm");
        dialog.vm.$emit("after-leave");
        vi.runAllTimers();
        await flushPromises();

        const picker = w.findComponent(DatePickerPopover);

        expect(picker.props("visible")).toBe(true);
        expect(picker.props("anchor")).toBe(lockButton(w).element);
        vi.useRealTimers();
        w.unmount();
    });

    it("opens a locked option's picker once an edit of it is confirmed, saving it as an override", async () => {
        vi.useFakeTimers();
        const w = await mountTask(
            ["update_task", "edit_locked_fields"],
            [
                header("name"),
                {
                    ...header("pick"),
                    header_usage: "single select",
                    single_select: true,
                    linked_id: "o1",
                },
            ],
            { id: "r1", name: "A", pick: null, locked_fields: ["pick"] },
        );

        await lockButton(w).trigger("click");

        const dialog = w
            .findAllComponents(ConfirmDialog)
            .find((d) => d.props("title") === "Edit a locked field?");

        dialog.vm.$emit("confirm");
        dialog.vm.$emit("after-leave");
        vi.runAllTimers();
        await flushPromises();

        const picker = w.findComponent({ name: "LinkedTableDialog" });

        expect(picker.props("open")).toBe(true);
        expect(picker.props("lockOverride")).toBe(true);
        vi.useRealTimers();
        w.unmount();
    });

    it.each([
        [
            "a read-only value",
            ["update_task"],
            { ...header("notes"), read_only: true },
            [],
            "Read-only for your role",
        ],
        [
            "a locked value",
            ["update_task"],
            header("notes"),
            ["notes"],
            "This field is locked and can't be edited here.",
        ],
    ])(
        "says why %s opens no editor when it is clicked",
        async (_, permissions, notes, locked, reason) => {
            const w = await mountTask(permissions, [header("name"), notes], {
                id: "r1",
                name: "A",
                notes: "kept",
                locked_fields: locked,
            });

            // A disabled button, as it is drawn here, takes no trigger().
            notesButton(w).element.dispatchEvent(new Event("pointerdown", { bubbles: true }));
            await flushPromises();

            expect(document.body.querySelector("[role='alert']")?.textContent.trim()).toBe(reason);
            expect(w.find("#task-field-1").exists()).toBe(false);
            w.unmount();
        },
    );

    it.each([
        ["a locked value", "notes", "kept", "#task-field-1"],
        ["a locked name", "name", "A", "input"],
    ])(
        "asks a role that may edit locked fields to edit %s anyway when it is clicked",
        async (_, field, shown, editor) => {
            const w = await mountTask(
                ["update_task", "edit_locked_fields"],
                [header("name"), header("notes")],
                { id: "r1", name: "A", notes: "kept", locked_fields: [field] },
            );
            const value = w.findAll("button").find((b) => b.text() === shown);

            value.element.dispatchEvent(new Event("pointerdown", { bubbles: true }));
            await flushPromises();

            const dialog = w.findComponent(ConfirmDialog);

            expect(dialog.props("open")).toBe(true);
            expect(document.body.querySelector("[role='alert']")).toBeNull();

            dialog.vm.$emit("confirm");
            dialog.vm.$emit("after-leave");
            await vi.waitFor(() => expect(w.find(editor).exists()).toBe(true));
            w.unmount();
        },
    );

    it("says why the name opens no editor when it is locked", async () => {
        const w = await mountTask(["update_task"], [header("name"), header("notes")], {
            id: "r1",
            name: "A",
            notes: "kept",
            locked_fields: ["name"],
        });
        const name = w.findAll("button").find((b) => b.text() === "A");

        name.element.dispatchEvent(new Event("pointerdown", { bubbles: true }));
        await flushPromises();

        expect(document.body.querySelector("[role='alert']")?.textContent.trim()).toBe(
            "This field is locked and can't be edited here.",
        );
        w.unmount();
    });
});
