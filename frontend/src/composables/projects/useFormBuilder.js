// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

import { ref, computed, onMounted, watch, nextTick } from "vue";
import { useRoute } from "vue-router";
import { useAlertStore } from "@/store/alerts";
import { useWorkspaceStore } from "@/store/workspaces";
import workspaceService from "@/services/workspaceService";
import formService from "@/services/formService";
import { extractErrorMessage } from "@/utils/errors";
import { t } from "@/i18n/index.js";
import { emptyFormData, normalizeFormData, mergeFormFields } from "@/utils/projects/forms";

export function useFormBuilder() {
    const route = useRoute();
    const alertStore = useAlertStore();
    const workspaceStore = useWorkspaceStore();

    const saving = ref(false);
    const allHeaders = ref([]);
    const isLoading = ref(true);

    const formData = ref(emptyFormData(route));

    // Form fields (WorkspaceFormField objects)
    const formFields = ref([]);

    const nameDialogOpen = ref(false);
    const newFormName = ref("");
    const nameInputRef = ref(null);
    const saveAsNewMode = ref(false);
    const uploadingCover = ref(false);
    const uploadingLogo = ref(false);

    const pendingUpload = ref(null);

    // Cover image drag-to-reposition
    const repositionMode = ref(false);
    const reposDragStart = ref(null); // { y, position }

    const coverImageUrl = computed(() =>
        formData.value.cover_image ? `/api/workspaces/file/${formData.value.cover_image}` : null,
    );

    const logoUrl = computed(() =>
        formData.value.logo ? `/api/workspaces/file/${formData.value.logo}` : null,
    );

    function reorderFields() {
        formFields.value.forEach((f, i) => {
            f.sort_order = i;
        });
    }

    async function uploadFormImage(type, file) {
        if (!formData.value.id) {
            pendingUpload.value = { type, file };
            saveForm();

            return;
        }

        const uploading = type === "cover" ? uploadingCover : uploadingLogo;

        uploading.value = true;
        try {
            const res = await formService.uploadFormImage(
                formData.value.workspace_id,
                formData.value.table_id,
                formData.value.id,
                file,
            );

            if (type === "cover") {
                formData.value.cover_image = res.data.filename;
            } else {
                formData.value.logo = res.data.filename;
            }

            // Auto-save so the image is immediately persisted to the DB
            await doSave();
        } catch (err) {
            alertStore.showError(extractErrorMessage(err));
        } finally {
            uploading.value = false;
        }
    }

    function onCoverImagePick(e) {
        const file = e.target.files?.[0];

        if (file) uploadFormImage("cover", file);
        e.target.value = "";
    }

    function onLogoPick(e) {
        const file = e.target.files?.[0];

        if (file) uploadFormImage("logo", file);
        e.target.value = "";
    }

    function removeCoverImage() {
        formData.value.cover_image = "";
    }

    function removeLogo() {
        formData.value.logo = "";
    }

    function startReposition() {
        repositionMode.value = true;
    }

    function doneReposition() {
        repositionMode.value = false;
    }

    function onReposDragStart(e) {
        if (!repositionMode.value) return;
        const clientY = e.touches ? e.touches[0].clientY : e.clientY;

        reposDragStart.value = { y: clientY, position: formData.value.cover_position ?? 50 };
        e.preventDefault();
    }

    function onReposDragMove(e) {
        if (!repositionMode.value || !reposDragStart.value) return;
        const clientY = e.touches ? e.touches[0].clientY : e.clientY;
        const el = e.currentTarget;
        const imgH = el.querySelector("img")?.naturalHeight || 400;
        const containerH = el.offsetHeight || 160;
        const ratio = containerH / imgH;
        const delta = clientY - reposDragStart.value.y;
        const percentDelta = (delta / containerH) * 100 * ratio;
        const newPos = Math.min(100, Math.max(0, reposDragStart.value.position - percentDelta));

        formData.value.cover_position = Math.round(newPos);
        e.preventDefault();
    }

    function onReposDragEnd() {
        reposDragStart.value = null;
    }

    function saveForm() {
        // New form. Ask for a name first via dialog.
        if (!formData.value.id) {
            saveAsNewMode.value = false;
            newFormName.value = "";
            nameDialogOpen.value = true;
            nextTick(() => nameInputRef.value?.focus());

            return;
        }

        doSave();
    }

    function saveAsNew() {
        saveAsNewMode.value = true;
        newFormName.value = "";
        nameDialogOpen.value = true;
        nextTick(() => nameInputRef.value?.focus());
    }

    async function confirmSave() {
        if (!newFormName.value.trim()) return;
        nameDialogOpen.value = false;
        if (saveAsNewMode.value) {
            saveAsNewMode.value = false;
            // Create a brand-new form: clear the ID so doSave() takes the create path
            formData.value.id = "";
            formData.value.name = newFormName.value.trim();
            // Also clear field IDs so the backend assigns new ones
            formFields.value = formFields.value.map((f) => ({ ...f, id: "", form_id: "" }));
            await doSave();
        } else {
            formData.value.name = newFormName.value.trim();
            await doSave();
        }
    }

    async function doSave() {
        saving.value = true;
        try {
            const payload = {
                form: { ...formData.value },
                fields: formFields.value.map((f, i) => ({ ...f, sort_order: i })),
            };

            let response;

            if (formData.value.id) {
                response = await formService.updateForm(
                    route.params.id,
                    route.params.tid,
                    formData.value.id,
                    payload.form,
                    payload.fields,
                );
            } else {
                response = await formService.createForm(
                    route.params.id,
                    route.params.tid,
                    payload.form,
                    payload.fields,
                );
            }

            const saved = response.data;
            const wasNew = !formData.value.id;

            formData.value = normalizeFormData(saved, route);
            if (Array.isArray(saved.fields) && saved.fields.length > 0) {
                formFields.value = saved.fields;
            }

            // Update the URL to reflect the new form ID without triggering a Vue Router
            // navigation (which would remount the component and wipe formData/formFields).
            if (wasNew && saved.id) {
                window.history.replaceState({}, "", `${route.path}/view/${saved.id}`);
                if (pendingUpload.value) {
                    const { type, file } = pendingUpload.value;

                    pendingUpload.value = null;
                    uploadFormImage(type, file);
                }
            }

            // Refresh the view list from the API so TopNavigation always shows the
            // new/renamed form. This also resolves any race with addToView which
            // might otherwise overwrite our optimistic store update.
            try {
                const wsRes = await workspaceService.getWorkspaceNav(route.params.id);
                const workspace = wsRes.data;
                let table = workspace?.tables?.find((t) => t.id === route.params.tid);

                if (!table && Array.isArray(workspace?.folders)) {
                    for (const folder of workspace.folders) {
                        table = folder.tables?.find((t) => t.id === route.params.tid);
                        if (table) break;
                    }
                }

                if (table) {
                    const gridView =
                        Array.isArray(table.options) && table.options.length > 0
                            ? { ...table.options[0], name: "Grid View" }
                            : null;

                    workspaceStore.setViewTypes([
                        ...(gridView ? [gridView] : []),
                        ...(table.views || []),
                    ]);
                }
            } catch (_e) {
                // Non-fatal: view list will update correctly on next navigation
            }

            workspaceStore.setSelectedView(formData.value.name);
            alertStore.showSuccess(t.value("projects.form_view.success.saved"));
        } catch (err) {
            alertStore.showError(extractErrorMessage(err));
        } finally {
            saving.value = false;
        }
    }

    async function loadFormData() {
        isLoading.value = true;
        // Always reset before loading so switching between forms never shows stale data
        formData.value = emptyFormData(route);
        formFields.value = [];

        // Load table headers and populate workspace store so LinkedTableDialog can find tables
        try {
            const res = await workspaceService.getWorkspaceNav(route.params.id);
            const ws = res.data;
            const allTables = [
                ...(ws?.tables || []),
                ...(ws?.folders?.flatMap((f) => f.tables || []) || []),
            ];

            workspaceStore.setWorkspaceTables(allTables);
            const table = allTables.find((t) => t.id === route.params.tid);

            allHeaders.value = table?.headers || [];
        } catch {
            alertStore.showError(t.value("projects.form_view.error.fields_load_failed"));
        }

        // Load existing form if editing
        if (route.params.fid) {
            // Pre-fill the ID so Save always tries to update, even if the load fails
            formData.value.id = route.params.fid;
            try {
                const res = await formService.getForm(
                    route.params.id,
                    route.params.tid,
                    route.params.fid,
                );
                const data = res.data;

                if (data && data.id) {
                    formData.value = normalizeFormData(data, route);
                    formFields.value = (data.fields || []).map((f) => ({
                        ...f,
                        header_name:
                            f.header_name ||
                            allHeaders.value.find((h) => h.id === f.header_id)?.name ||
                            f.header_id,
                    }));
                }
            } catch (err) {
                alertStore.showError(extractErrorMessage(err));
            }
        }

        // Merge all table headers into formFields; new ones appear with toggle off.
        syncAllFields();
        isLoading.value = false;
    }

    function syncAllFields() {
        formFields.value = mergeFormFields(allHeaders.value, formFields.value, formData.value.id);
    }

    onMounted(loadFormData);

    watch(
        () => route.params.fid,
        () => loadFormData(),
    );

    watch(allHeaders, () => {
        syncAllFields();
    });

    return {
        formData,
        formFields,
        allHeaders,
        isLoading,
        saving,
        nameDialogOpen,
        newFormName,
        nameInputRef,
        saveAsNewMode,
        uploadingCover,
        uploadingLogo,
        repositionMode,
        reposDragStart,
        coverImageUrl,
        logoUrl,
        reorderFields,
        onCoverImagePick,
        onLogoPick,
        removeCoverImage,
        removeLogo,
        startReposition,
        doneReposition,
        onReposDragStart,
        onReposDragMove,
        onReposDragEnd,
        saveForm,
        saveAsNew,
        confirmSave,
        doSave,
        loadFormData,
        syncAllFields,
    };
}
