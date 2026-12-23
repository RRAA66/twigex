// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

import { describe, it, expect, vi, beforeEach } from "vitest";
import { createPinia, setActivePinia } from "pinia";
import { handleEvent } from "@/js/websocket";
import { useAlertStore } from "@/store/alerts";

vi.mock("@/services/userService", () => ({ default: {} }));
vi.mock("@/services/chatService", () => ({ default: {} }));
vi.mock("@/services/notificationService", () => ({ default: {} }));

describe("task_export_ready", () => {
    beforeEach(() => setActivePinia(createPinia()));

    it("shows the export's download link until it is closed", () => {
        handleEvent({
            event: "task_export_ready",
            app: "projects",
            data: { job_id: "j1", file_name: "Shop.csv" },
        });

        const alert = useAlertStore();

        expect(alert.show).toBe(true);
        expect(alert.link).toBe("/api/workspaces/all-workspace-tasks/export/jobs/j1");
        expect(alert.linkLabel).not.toBe("");
    });
});
