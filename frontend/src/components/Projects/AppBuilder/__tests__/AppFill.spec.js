// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

import { beforeEach, describe, expect, it, vi } from "vitest";
import { h } from "vue";
import { flushPromises, mount } from "@vue/test-utils";
import { createPinia, setActivePinia } from "pinia";
import { createMemoryHistory, createRouter, RouterView } from "vue-router";
import ConfirmDialog from "@/components/ConfirmDialog.vue";
import AppFill from "@/components/Projects/AppBuilder/AppFill.vue";
import MyAppSubmissions from "@/components/Projects/AppBuilder/MyAppSubmissions.vue";
import appService from "@/services/appService";

vi.mock("@/js/websocket", () => ({
    initialize: vi.fn(),
    close: vi.fn(),
    onProjectChange: () => () => {},
}));

vi.mock("@/services/appService", () => ({
    default: {
        getPublicApp: vi.fn(),
        submitPublicApp: vi.fn(),
        getMyAppSubmissions: vi.fn(),
        getMyAppSubmission: vi.fn(),
        getPublicAppListSection: vi.fn(),
        getPublicLinkedItems: vi.fn(),
        uploadPublicAppFiles: vi.fn(),
    },
}));

const formSection = {
    id: "s1",
    name: "Invoices",
    section_type: "form",
    table_id: "t1",
    workspace_id: "w1",
    auto_number_field: "number",
    fields: [
        { header_name: "name", label: "Title", field_type: "text", visible: true, required: true },
        { header_name: "notes", label: "Notes", field_type: "text", visible: true },
        { header_name: "number", label: "Number", field_type: "text", visible: true },
        { header_name: "secret", label: "Secret", field_type: "text", visible: false },
    ],
};

const app = {
    id: "a1",
    name: "Invoice",
    description: "Bill a client",
    accent_color: "#ff0000",
    workspace_id: "w1",
    sections: [formSection],
};

function httpError(status, error = "Nope") {
    return Object.assign(new Error(error), { response: { status, data: { error } } });
}

async function mountFill(props = { token: "tok" }) {
    setActivePinia(createPinia());
    const w = mount(AppFill, { props, attachTo: document.body });

    await flushPromises();

    return w;
}

async function mountRoutedFill() {
    const pinia = createPinia();

    setActivePinia(pinia);

    const router = createRouter({
        history: createMemoryHistory(),
        routes: [
            {
                path: "/app/:token",
                component: { render: () => h(AppFill, { token: "tok", live: true }) },
            },
            { path: "/elsewhere", name: "elsewhere", component: { render: () => null } },
        ],
    });

    await router.push("/app/tok");

    const w = mount(
        { render: () => h(RouterView) },
        { global: { plugins: [pinia, router] }, attachTo: document.body },
    );

    await flushPromises();

    return { w, router };
}

function unloadPrevented() {
    const event = new Event("beforeunload", { cancelable: true });

    window.dispatchEvent(event);

    return event.defaultPrevented;
}

function titleInput(w) {
    const label = w.findAll("label").find((l) => l.text().startsWith("Title"));

    return w.find(`[id="${label.attributes("for")}"]`);
}

describe("AppFill", () => {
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
        appService.getPublicApp.mockResolvedValue({ data: app });
        appService.getMyAppSubmissions.mockResolvedValue({ data: [] });
    });

    it("draws the app in a card with its accent, a hidden honeypot and its sections", async () => {
        const w = await mountFill();

        expect(w.find("form").attributes("style")).toContain("border-top-color");
        expect(w.find("h1").text()).toBe("Invoice");
        expect(w.text()).toContain("Bill a client");
        expect(w.find("h2").text()).toBe("Invoices");
        expect(w.find("h2").element.nextElementSibling?.textContent ?? "").not.toContain("Form");
        expect(w.text()).not.toContain("Secret");
        expect(w.find("[aria-readonly='true']").text()).toBe("Auto-generated");

        const honeypot = w.find("input[tabindex='-1']");

        expect(honeypot.element.parentElement.getAttribute("aria-hidden")).toBe("true");
        expect(w.text()).toContain("My submissions");
        expect(w.findComponent(MyAppSubmissions).props("accentColor")).toBe("#ff0000");
        w.unmount();
    });

    it.each([
        [403, "You do not have access to this app."],
        [404, "This app could not be found."],
    ])("shows a %i as a message, not a form", async (code, message) => {
        appService.getPublicApp.mockRejectedValue(httpError(code));
        const w = await mountFill();

        expect(w.find("form").exists()).toBe(false);
        expect(w.text()).toContain(message);
        w.unmount();
    });

    it("keeps a form without a lines table at the narrower width", async () => {
        const w = await mountFill();

        expect(w.find("form").classes()).toContain("max-w-2xl");
        w.unmount();
    });

    it("offers to try again after a failed load", async () => {
        appService.getPublicApp.mockRejectedValueOnce(httpError(500, "Down"));
        const w = await mountFill();

        expect(w.text()).toContain("Down");
        await w.find("button").trigger("click");
        await flushPromises();

        expect(w.find("form").exists()).toBe(true);
        w.unmount();
    });

    it("marks an empty required field instead of sending", async () => {
        const w = await mountFill();

        await w.find("form").trigger("submit");
        await flushPromises();

        const input = titleInput(w);
        const errorId = input.attributes("aria-describedby");

        expect(appService.submitPublicApp).not.toHaveBeenCalled();
        expect(input.attributes("aria-invalid")).toBe("true");
        expect(w.find(`[id="${errorId}"]`).text()).toBe("This field is required");

        await input.setValue("Order");
        await flushPromises();

        expect(titleInput(w).attributes("aria-invalid")).toBeUndefined();
        w.unmount();
    });

    it("marks the Name required when no rule names the row, and says why Submit did nothing", async () => {
        const unmarked = {
            ...formSection,
            fields: formSection.fields.map((f) => ({ ...f, required: false })),
        };

        appService.getPublicApp.mockResolvedValue({ data: { ...app, sections: [unmarked] } });
        const w = await mountFill();
        const label = w.findAll("label").find((l) => l.text().startsWith("Title"));

        expect(label.text()).toBe("Title *");

        await w.find("form").trigger("submit");
        await flushPromises();

        expect(appService.submitPublicApp).not.toHaveBeenCalled();
        expect(w.find("[role='alert']").text()).toBe(
            "Fill in the fields marked in red, then submit again.",
        );
        w.unmount();
    });

    it("counts a required answer of only spaces as empty", async () => {
        const w = await mountFill();

        await titleInput(w).setValue("   ");
        await w.find("form").trigger("submit");
        await flushPromises();

        expect(appService.submitPublicApp).not.toHaveBeenCalled();
        expect(titleInput(w).attributes("aria-invalid")).toBe("true");
        w.unmount();
    });

    it("sends every row with the honeypot, then thanks the user", async () => {
        appService.submitPublicApp.mockResolvedValue({ data: {} });
        const w = await mountFill();

        await titleInput(w).setValue("Order");
        await w.find("form").trigger("submit");
        await flushPromises();

        expect(appService.submitPublicApp).toHaveBeenCalledWith("tok", {
            sections: [
                {
                    section_id: "s1",
                    table_id: "t1",
                    workspace_id: "w1",
                    fields: { name: "Order", notes: "", number: "" },
                },
            ],
            honeypot: "",
        });
        expect(w.text()).toContain("Thank you!");
        expect(w.text()).toContain("Your response has been recorded.");

        await w.find("button").trigger("click");

        expect(w.find("form").exists()).toBe(true);
        expect(titleInput(w).element.value).toBe("");
        w.unmount();
    });

    it("thanks the user with only the app's own message when it has one", async () => {
        appService.getPublicApp.mockResolvedValue({
            data: { ...app, success_message: "Invoice sent to accounting." },
        });
        appService.submitPublicApp.mockResolvedValue({ data: {} });
        const w = await mountFill();

        await titleInput(w).setValue("Order");
        await w.find("form").trigger("submit");
        await flushPromises();

        expect(w.text()).toContain("Invoice sent to accounting.");
        expect(w.text()).not.toContain("Thank you!");
        w.unmount();
    });

    it("shows the app's cover and logo", async () => {
        appService.getPublicApp.mockResolvedValue({
            data: { ...app, cover_image: "f-cover", cover_position: 30, logo: "f-logo" },
        });
        const w = await mountFill();
        const srcs = w.findAll("img").map((img) => img.attributes("src"));

        expect(srcs).toContain("/api/workspaces/w1/file/f-cover");
        expect(srcs).toContain("/api/workspaces/w1/file/f-logo");
        w.unmount();
    });

    it("says why the server refused, as an alert", async () => {
        appService.submitPublicApp.mockRejectedValue(httpError(400, "Too many rows"));
        const w = await mountFill();

        await titleInput(w).setValue("Order");
        await w.find("form").trigger("submit");
        await flushPromises();

        expect(w.find("[role='alert']").text()).toBe("Too many rows");
        expect(w.text()).not.toContain("Thank you!");
        w.unmount();
    });

    it("lets a member who cannot submit read the app, without a submit button", async () => {
        appService.getPublicApp.mockResolvedValue({ data: { ...app, access_incomplete: true } });
        const w = await mountFill();

        expect(w.find("[role='status']").text()).toContain("You cannot submit this app");
        expect(w.find("fieldset").attributes("disabled")).toBeDefined();
        expect(w.find("button[type='submit']").exists()).toBe(false);
        w.unmount();
    });

    it("tells a member there is nothing in the app for them", async () => {
        appService.getPublicApp.mockResolvedValue({
            data: {
                ...app,
                sections: [{ ...formSection, fields: [{ ...formSection.fields[3] }] }],
            },
        });
        const w = await mountFill();

        expect(w.text()).toContain("There is nothing in this app for you to fill in.");
        expect(w.text()).not.toContain("Add a section");
        w.unmount();
    });

    it("checks a draft in the preview but sends nothing", async () => {
        const draft = {
            ...app,
            sections: [{ ...formSection, auto_number_prefix: "INV-", auto_number_padding: 3 }],
        };
        const w = await mountFill({ token: "tok", draft, preview: true });

        expect(appService.getPublicApp).not.toHaveBeenCalled();
        // The real number is the server's next one, which the preview cannot
        // know, so it says so as the app does.
        expect(w.find("[aria-readonly='true']").text()).toBe("Auto-generated");
        expect(w.text()).not.toContain("My submissions");

        await titleInput(w).setValue("Order");
        await w.find("form").trigger("submit");
        await flushPromises();

        expect(appService.submitPublicApp).not.toHaveBeenCalled();
        expect(w.text()).toContain("Thank you!");
        expect(w.text()).toContain("nothing sent here is saved");
        w.unmount();
    });

    it("shows the app's totals once, below the lines they add up", async () => {
        const invoice = {
            ...formSection,
            aggregation_rules: [
                { target_field: "net", source_section_id: "s2", source_field: "amount", op: "SUM" },
            ],
            fields: [
                ...formSection.fields,
                { header_name: "net", label: "Net total", field_type: "decimal", visible: true },
            ],
        };
        const lines = {
            id: "s2",
            name: "Items",
            section_type: "repeating",
            display_mode: "table",
            table_id: "t2",
            workspace_id: "w1",
            fields: [
                {
                    header_name: "amount",
                    label: "Amount",
                    field_type: "calculations",
                    visible: true,
                },
            ],
        };

        appService.getPublicApp.mockResolvedValue({ data: { ...app, sections: [invoice, lines] } });
        const w = await mountFill();
        const section = (name) => w.findAll("section").find((el) => el.find("h2").text() === name);

        expect(section("Invoices").text()).not.toContain("Net total");
        expect(section("Items").text()).toContain("Net total");
        expect(w.text().match(/Net total/g)).toHaveLength(1);
        // A lines table gets a wider card than a form's fields alone.
        expect(w.find("form").classes()).toContain("max-w-4xl");
        w.unmount();
    });

    it("asks to save before previewing a section the server does not have yet", async () => {
        const draft = {
            ...app,
            sections: [
                formSection,
                {
                    id: "s2",
                    name: "Clients",
                    section_type: "list",
                    table_id: "t2",
                    unsaved: true,
                    fields: [{ header_name: "name", label: "Name", visible: true }],
                },
            ],
        };
        const w = await mountFill({ token: "tok", draft, preview: true });

        expect(w.text()).toContain("Save the app to preview this section with live data");
        expect(appService.getPublicAppListSection).not.toHaveBeenCalled();
        w.unmount();
    });

    it("shows a Simple amount of decimal fields with two decimals", async () => {
        const lines = {
            ...formSection,
            fields: [
                { header_name: "qty", label: "Qty", field_type: "decimal", visible: true },
                { header_name: "price", label: "Price", field_type: "decimal", visible: true },
                {
                    header_name: "net",
                    label: "Net",
                    field_type: "calculations",
                    visible: true,
                    formula: {
                        name: "PRODUCT",
                        args: [
                            { type: "field", value: "qty" },
                            { type: "field", value: "price" },
                        ],
                    },
                },
            ],
        };

        appService.getPublicApp.mockResolvedValue({ data: { ...app, sections: [lines] } });
        const w = await mountFill();
        const input = (name) => {
            const label = w.findAll("label").find((l) => l.text().startsWith(name));

            return w.find(`[id="${label.attributes("for")}"]`);
        };

        await input("Qty").setValue("1");
        await input("Price").setValue("3.5");
        await flushPromises();

        expect(w.find("[aria-readonly='true']").text()).toBe("3.50");
        w.unmount();
    });

    it("leaves an app nothing was typed into without asking", async () => {
        const { w, router } = await mountRoutedFill();

        expect(unloadPrevented()).toBe(false);

        await router.push("/elsewhere");
        await flushPromises();

        expect(router.currentRoute.value.name).toBe("elsewhere");
        w.unmount();
    });

    it("asks before leaving an app with answers not submitted", async () => {
        const { w, router } = await mountRoutedFill();

        await titleInput(w).setValue("Order");

        expect(unloadPrevented()).toBe(true);

        router.push("/elsewhere");
        await flushPromises();

        const dialog = w.findComponent(ConfirmDialog);

        expect(dialog.props("open")).toBe(true);
        expect(router.currentRoute.value.name).not.toBe("elsewhere");

        dialog.vm.$emit("close");
        await flushPromises();
        expect(router.currentRoute.value.name).not.toBe("elsewhere");
        expect(titleInput(w).element.value).toBe("Order");

        router.push("/elsewhere");
        await flushPromises();
        w.findComponent(ConfirmDialog).vm.$emit("confirm");
        await flushPromises();
        expect(router.currentRoute.value.name).toBe("elsewhere");
        w.unmount();
        expect(unloadPrevented()).toBe(false);
    });

    it("leaves without asking once the answers are submitted", async () => {
        appService.submitPublicApp.mockResolvedValue({ data: {} });
        const { w, router } = await mountRoutedFill();

        await titleInput(w).setValue("Order");
        await w.find("form").trigger("submit");
        await flushPromises();

        expect(unloadPrevented()).toBe(false);

        await router.push("/elsewhere");
        await flushPromises();

        expect(router.currentRoute.value.name).toBe("elsewhere");
        w.unmount();
    });
});
