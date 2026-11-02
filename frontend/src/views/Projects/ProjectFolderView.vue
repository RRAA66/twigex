<!--
Copyright (c) 2022 Twigex, SIA.
SPDX-License-Identifier: AGPL-3.0-only
-->

<template>
    <div class="flex h-full flex-col bg-white">
        <div class="flex min-h-0 flex-1 flex-col overflow-y-auto">
            <div class="flex w-full flex-1 flex-col px-4 py-6 sm:px-6">
                <!-- Columns are at least 15rem; with few items the grid keeps
                     empty tracks rather than stretching the cards. -->
                <ul
                    v-if="paginatedItems.length"
                    role="list"
                    class="grid grid-cols-[repeat(auto-fill,minmax(15rem,1fr))] gap-4"
                >
                    <li
                        v-for="item in paginatedItems"
                        :key="item.id"
                        :class="[
                            'bg-white ring-1 ring-black/5 data-[drop-target]:bg-indigo-50 data-[drop-target]:ring-1 data-[drop-target]:ring-indigo-500',
                            dragged?.id === item.id ? 'opacity-50' : '',
                            'group relative flex cursor-pointer items-center gap-x-3 rounded-lg p-4 shadow-sm transition-shadow hover:shadow-md',
                        ]"
                        :data-move-target="item.id"
                        @click="navigateToFolder(item)"
                        @contextmenu.stop.prevent="togglePopover($event, item)"
                        @pointerdown="pressItem($event, item)"
                    >
                        <div
                            :class="[
                                item.isFolder
                                    ? 'bg-indigo-50 text-indigo-600'
                                    : 'bg-sky-50 text-sky-600',
                                'flex h-10 w-10 flex-none items-center justify-center rounded-lg relative',
                            ]"
                        >
                            <FolderIcon v-if="item.isFolder" class="h-6 w-6" aria-hidden="true" />
                            <template v-else>
                                <component
                                    :is="tableIcon(item)"
                                    class="h-6 w-6 cursor-pointer"
                                    aria-hidden="true"
                                    @click.stop="
                                        iconPickerItemId =
                                            iconPickerItemId === item.id ? null : item.id
                                    "
                                />
                                <div
                                    v-if="iconPickerItemId === item.id"
                                    class="absolute z-50 top-full left-0 mt-1 bg-white border border-gray-200 rounded-lg shadow-lg p-2 grid grid-cols-5 gap-1"
                                    style="width: 196px"
                                    @click.stop
                                    @mousedown.stop
                                >
                                    <button
                                        v-for="ic in TABLE_ICONS"
                                        :key="ic.name"
                                        type="button"
                                        :title="ic.name.replace('Icon', '')"
                                        :class="[
                                            'p-1.5 rounded hover:bg-indigo-50 flex items-center justify-center',
                                            item.icon === ic.name
                                                ? 'bg-indigo-100 text-indigo-600'
                                                : 'text-gray-500',
                                        ]"
                                        @click="pickIcon(item, route.params.id, ic.name)"
                                    >
                                        <component :is="ic.component" class="h-5 w-5" />
                                    </button>
                                </div>
                            </template>
                        </div>
                        <div class="min-w-0 flex-auto">
                            <p
                                class="truncate text-sm font-semibold text-gray-900"
                                :title="itemName(item)"
                            >
                                {{ itemName(item) }}
                            </p>
                            <p class="mt-0.5 truncate text-xs text-gray-500">
                                {{ itemDetail(item) }}
                            </p>
                        </div>
                        <ItemActionsMenu
                            v-if="canManage(item)"
                            :item="item"
                            :can-edit="canEditItem(item)"
                            :can-delete="canDeleteItem(item)"
                            @move="movingItem = $event"
                            @edit="itemActions?.rename($event)"
                            @delete="itemActions?.remove($event)"
                        />
                    </li>
                </ul>

                <div v-else-if="folder" class="m-auto text-center">
                    <FolderOpenIcon class="mx-auto h-12 w-12 text-gray-300" aria-hidden="true" />
                    <h3 class="mt-2 text-sm font-semibold text-gray-900">
                        {{ t("projects.folder_view.empty_title") }}
                    </h3>
                    <p class="mt-1 text-sm text-gray-500">
                        {{ t("projects.folder_view.empty_hint") }}
                    </p>
                </div>

                <ul
                    v-if="workspaceApps.length"
                    role="list"
                    class="mt-4 grid grid-cols-[repeat(auto-fill,minmax(15rem,1fr))] gap-4"
                >
                    <li
                        v-for="app in workspaceApps"
                        :key="app.id"
                        class="group relative flex cursor-pointer items-center gap-x-3 rounded-lg p-4 shadow-sm ring-1 ring-black/5 transition-shadow hover:shadow-md"
                        @click="
                            router.push({
                                name: 'app-builder',
                                params: { id: route.params.id, appId: app.id },
                            })
                        "
                    >
                        <div
                            class="flex h-10 w-10 flex-none items-center justify-center rounded-lg bg-indigo-50 text-indigo-600"
                        >
                            <RectangleGroupIcon class="h-6 w-6" aria-hidden="true" />
                        </div>
                        <div class="min-w-0 flex-auto">
                            <p
                                class="truncate text-sm font-semibold text-gray-900"
                                :title="app.name"
                            >
                                {{ app.name }}
                            </p>
                            <p class="mt-0.5 truncate text-xs text-gray-500">
                                {{ t("projects.app_builder.app_label") }}
                            </p>
                        </div>
                    </li>
                </ul>
            </div>
        </div>

        <div v-if="totalItems > itemsPerPage" class="flex-shrink-0 bg-white">
            <PaginationProjectFolder
                :currentPage="currentPage"
                :totalItems="totalItems"
                :itemsPerPage="itemsPerPage"
                @update:currentPage="updateCurrentPage"
            />
        </div>

        <NavigationItemMenu
            ref="itemActions"
            :visible="popoverVisible"
            :anchor="popoverAnchor"
            :item="activePopoverItem"
            @close="
                popoverVisible = false;
                activePopoverItem = null;
            "
            @move="movingItem = $event"
        />

        <MoveItemDialog :open="!!movingItem" :item="movingItem" @close="movingItem = null" />
    </div>
</template>

<script setup>
import { ref, shallowRef, computed, watch, nextTick, onMounted } from "vue";
import { anchorFromEvent } from "@/composables/useAnchoredPopup";
import { useRoute, useRouter } from "vue-router";
import { useWorkspaceStore } from "@/store/workspaces";
import { useWorkspaceRolesStore } from "@/store/workspaceRoles";
import NavigationItemMenu from "@/components/Projects/Menu/NavigationItemMenu.vue";
import ItemActionsMenu from "@/components/Projects/Menu/ItemActionsMenu.vue";

import { t } from "@/i18n/index.js";
import { DocumentIcon } from "@heroicons/vue/24/solid";
import {
    FolderIcon,
    FolderOpenIcon,
    TableCellsIcon,
    ChartBarIcon,
    CalendarIcon,
    ListBulletIcon,
    ClipboardDocumentListIcon,
    CircleStackIcon,
    ServerIcon,
    BookOpenIcon,
    SparklesIcon,
    Squares2X2Icon,
    RectangleStackIcon,
    QueueListIcon,
    PresentationChartBarIcon,
    NumberedListIcon,
    FlagIcon,
    StarIcon,
    BoltIcon,
    UserCircleIcon,
    MapPinIcon,
    GlobeAltIcon,
    PhotoIcon,
    TagIcon,
    FireIcon,
    HomeIcon,
    DocumentIcon as DocumentIconOutline,
    RectangleGroupIcon,
} from "@heroicons/vue/24/outline";
import workspaceService from "@/services/workspaceService";
import appService from "@/services/appService";
import { useAlertStore } from "@/store/alerts";
import { extractErrorMessage } from "@/utils/errors";
import PaginationProjectFolder from "@/components/Projects/Navigation/PaginationProjectFolder.vue";
import MoveItemDialog from "@/components/Projects/Dialogs/MoveItemDialog.vue";
import { useMoveProjectItem } from "@/composables/projects/useMoveProjectItem";
import { findTreeNode } from "@/utils/projects/tree";

const route = useRoute();
const router = useRouter();
const workspaceStore = useWorkspaceStore();
const rolesStore = useWorkspaceRolesStore();
const alertStore = useAlertStore();
const folder = ref(null);
const currentPage = ref(1);
const itemsPerPage = ref(20);

const movingItem = ref(null);
const { dragged, pressItem } = useMoveProjectItem();

const workspaceApps = ref([]);

async function loadWorkspaceApps() {
    if (!route.params.id) return;
    try {
        const res = await appService.getWorkspaceApps(route.params.id);

        workspaceApps.value = res?.data || [];
    } catch (err) {
        alertStore.showError(extractErrorMessage(err));
    }
}

onMounted(loadWorkspaceApps);
watch(() => route.params.id, loadWorkspaceApps);

const TABLE_ICONS = [
    { name: "DocumentIcon", component: DocumentIconOutline },
    { name: "TableCellsIcon", component: TableCellsIcon },
    { name: "ChartBarIcon", component: ChartBarIcon },
    { name: "CalendarIcon", component: CalendarIcon },
    { name: "ListBulletIcon", component: ListBulletIcon },
    { name: "ClipboardDocumentListIcon", component: ClipboardDocumentListIcon },
    { name: "CircleStackIcon", component: CircleStackIcon },
    { name: "ServerIcon", component: ServerIcon },
    { name: "BookOpenIcon", component: BookOpenIcon },
    { name: "SparklesIcon", component: SparklesIcon },
    { name: "Squares2X2Icon", component: Squares2X2Icon },
    { name: "RectangleStackIcon", component: RectangleStackIcon },
    { name: "QueueListIcon", component: QueueListIcon },
    { name: "PresentationChartBarIcon", component: PresentationChartBarIcon },
    { name: "NumberedListIcon", component: NumberedListIcon },
    { name: "FlagIcon", component: FlagIcon },
    { name: "StarIcon", component: StarIcon },
    { name: "BoltIcon", component: BoltIcon },
    { name: "UserCircleIcon", component: UserCircleIcon },
    { name: "MapPinIcon", component: MapPinIcon },
    { name: "GlobeAltIcon", component: GlobeAltIcon },
    { name: "PhotoIcon", component: PhotoIcon },
    { name: "TagIcon", component: TagIcon },
    { name: "FireIcon", component: FireIcon },
    { name: "HomeIcon", component: HomeIcon },
];

const iconMap = Object.fromEntries(TABLE_ICONS.map((i) => [i.name, i.component]));

function tableIcon(item) {
    return item.icon && iconMap[item.icon] ? iconMap[item.icon] : DocumentIcon;
}

const iconPickerItemId = ref(null);

async function pickIcon(item, workspaceId, iconName) {
    iconPickerItemId.value = null;
    if (item.icon === iconName) return;
    const previousIcon = item.icon;

    workspaceStore.updateFolderIcon(item.id, iconName);
    try {
        await workspaceService.updateTableIcon(workspaceId, item.id, iconName);
    } catch (err) {
        workspaceStore.updateFolderIcon(item.id, previousIcon);
        alertStore.showError(extractErrorMessage(err));
    }
}

function canEditItem(item) {
    return item.isFolder
        ? rolesStore.hasPermissionToUpdateWorkspaceFolder
        : rolesStore.hasPermissionToUpdateWorkspaceTable;
}

function canDeleteItem(item) {
    return item.isFolder
        ? rolesStore.hasPermissionToDeleteWorkspaceFolder
        : rolesStore.hasPermissionToDeleteWorkspaceTable;
}

function canManage(item) {
    return canEditItem(item) || canDeleteItem(item);
}

const itemActions = ref(null);

function itemName(item) {
    return item.display_name?.String || item.name;
}

function itemDetail(item) {
    if (!item.isFolder) return t.value("projects.folder_view.table");
    const count = item.children?.length || 0;

    return t.value("projects.folder_view.folder_items", { count });
}

const activePopoverItem = ref(null); // Tracks which item the popover is active for
const popoverVisible = ref(false); // Tracks popover visibility
const popoverAnchor = shallowRef(null);

function togglePopover(event, item) {
    if (!canManage(item)) {
        return;
    }

    if (popoverVisible.value && activePopoverItem.value === item) {
        popoverVisible.value = false;
        activePopoverItem.value = null;
    } else {
        popoverVisible.value = true;
        activePopoverItem.value = item; // Set workspace or table
        popoverAnchor.value = anchorFromEvent(event);
    }
}

const workspacesReady = computed(() => workspaceStore.getWorkspaceFolders.length > 0);

const currentWorkspace = computed({
    get() {
        return workspaceStore.getCurrentWorkspace;
    },
    set(value) {
        workspaceStore.setCurrentWorkspace(value);
    },
});

watch(
    () => workspaceStore.getWorkspacesReady,
    () => {
        refreshFolderTree({ fid: route.params.fid, id: route.params.id });
    },
);

async function refreshFolderTree({ fid, id }) {
    const isReady = workspaceStore.getWorkspacesReady;

    if (!isReady) {
        const newWorkspace = workspaceStore.getWorkspaces.find((ws) => ws.id === id);

        if (newWorkspace) {
            if (!newWorkspace.children || newWorkspace.children.length === 0) {
                const defaultProject = workspaceStore.getWorkspaceFolders.find(
                    (table) => table.workspace_id === id,
                );

                if (defaultProject) {
                    newWorkspace.children = [defaultProject];
                }
            }

            folder.value = {
                id: "root",
                name: newWorkspace.name || "New Workspace",
                isFolder: true,
                children: newWorkspace.children || [],
            };

            return;
        }

        folder.value = {
            id: "root",
            name: "New Workspace",
            isFolder: true,
            children: [],
        };

        return;
    }

    await nextTick();

    const currentWorkspace = workspaceStore.getWorkspaces.find((ws) => ws.id === id);

    if (!currentWorkspace) {
        folder.value = {
            id: "root",
            name: "New Workspace",
            isFolder: true,
            children: [],
        };

        return;
    }

    if (fid) {
        const foundFolder = findTreeNode(workspaceStore.getWorkspaceFolders, fid);

        if (foundFolder) {
            folder.value = foundFolder;
        } else {
            folder.value = null;
        }
    } else {
        folder.value = {
            id: "root",
            name: currentWorkspace.name || "Workspace Root",
            isFolder: true,
            children: currentWorkspace.children || [],
        };
    }
}

watch(
    () => [
        route.params.fid,
        route.params.id,
        workspacesReady.value,
        currentWorkspace.value,
        workspaceStore.getWorkspacesReady,
    ],
    async ([fid, id, isReady]) => {
        if (!isReady) {
            const newWorkspace = workspaceStore.getWorkspaces.find((ws) => ws.id === id);

            if (newWorkspace) {
                if (!newWorkspace.children || newWorkspace.children.length === 0) {
                    const defaultProject = workspaceStore.getWorkspaceFolders.find(
                        (table) => table.workspace_id === id,
                    );

                    if (defaultProject) {
                        newWorkspace.children = [defaultProject];
                    }
                }

                folder.value = {
                    id: "root",
                    name: newWorkspace.name || "New Workspace",
                    isFolder: true,
                    children: newWorkspace.children || [],
                };

                return;
            }

            folder.value = {
                id: "root",
                name: "New Workspace",
                isFolder: true,
                children: [],
            };

            return;
        }

        await nextTick();

        const currentWorkspace = workspaceStore.getWorkspaces.find((ws) => ws.id === id);

        if (!currentWorkspace) {
            folder.value = {
                id: "root",
                name: "New Workspace",
                isFolder: true,
                children: [],
            };

            return;
        }

        if (fid) {
            const foundFolder = findTreeNode(workspaceStore.getWorkspaceFolders, fid);

            if (foundFolder) {
                folder.value = foundFolder;
            } else {
                folder.value = null;
            }
        } else {
            folder.value = {
                id: "root",
                name: currentWorkspace.name || "Workspace Root",
                isFolder: true,
                children: currentWorkspace.children || [],
            };
        }
    },
    { deep: true, immediate: true },
);

const totalItems = computed(() => {
    return folder.value ? folder.value.children.length : 0;
});

const paginatedItems = computed(() => {
    if (!folder.value) return [];
    const start = (currentPage.value - 1) * itemsPerPage.value;

    return folder.value.children.slice(start, start + itemsPerPage.value);
});

const selectedWorkspace = computed({
    get() {
        return workspaceStore.getWorkspace;
    },
    set(value) {
        workspaceStore.setWorkspace(value);
    },
});

// Navigate to subfolder and update route
function navigateToFolder(item) {
    if (item.isFolder) {
        // Navigate to folder
        router.push({
            name: "project-folder",
            params: { id: selectedWorkspace.value.id, fid: item.id },
        });
    } else {
        workspaceStore.setSortOptions([{ field: "", direction: "asc" }]);
        // Navigate to project using the correct path
        router.push(`/projects/${selectedWorkspace.value.id}/grid/${item.id}/view/${item.view_id}`);
    }
}

// Find the folder by ID in the folder tree

watch(
    () => workspaceStore.getWorkspacesReady,
    () => {
        refreshFolderTree({ fid: route.params.fid, id: route.params.id });
    },
);

// Update the current page
const updateCurrentPage = (page) => {
    currentPage.value = page;
};
</script>
