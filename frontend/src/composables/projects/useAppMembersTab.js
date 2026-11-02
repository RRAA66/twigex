// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

import { ref } from "vue";
import appService from "@/services/appService";
import workspaceService from "@/services/workspaceService";
import { useAlertStore } from "@/store/alerts";
import { extractErrorMessage } from "@/utils/errors";

// App Builder's Access tab: member search/add/update/remove — extracted
// from AppBuilderView.vue.
export function useAppMembersTab(workspaceId, appId, ownerUserId) {
    const alertStore = useAlertStore();

    const appMembers = ref([]);
    const membersLoading = ref(false);
    const memberSearch = ref("");
    const memberSearchResults = ref([]);

    async function loadMembers() {
        if (!appId.value) return;
        membersLoading.value = true;
        try {
            const res = await appService.getAppMembers(workspaceId.value, appId.value);

            appMembers.value = res?.data || [];
        } catch (e) {
            alertStore.showError(extractErrorMessage(e));
        } finally {
            membersLoading.value = false;
        }
    }

    let searchTimer = null;

    function searchWorkspaceMembers() {
        clearTimeout(searchTimer);
        if (!memberSearch.value.trim()) {
            memberSearchResults.value = [];

            return;
        }

        searchTimer = setTimeout(async () => {
            try {
                const res = await workspaceService.searchWorkspaceMembers(
                    workspaceId.value,
                    memberSearch.value,
                    20,
                    0,
                );
                const existing = new Set(appMembers.value.map((m) => m.user_id));

                memberSearchResults.value = (res?.data || []).filter(
                    (u) => !existing.has(u.id) && u.id !== ownerUserId.value,
                );
            } catch (err) {
                memberSearchResults.value = [];
                alertStore.showError(extractErrorMessage(err));
            }
        }, 300);
    }

    async function addMember(u) {
        try {
            await appService.addAppMember(workspaceId.value, appId.value, {
                user_id: u.id,
                can_view_submissions: false,
                max_perm_level: 0,
            });
            memberSearch.value = "";
            memberSearchResults.value = [];
            await loadMembers();
        } catch (e) {
            alertStore.showError(extractErrorMessage(e));
        }
    }

    async function updateMember(m, patch) {
        try {
            await appService.addAppMember(workspaceId.value, appId.value, {
                user_id: m.user_id,
                can_view_submissions: patch.can_view_submissions ?? m.can_view_submissions,
                max_perm_level: patch.max_perm_level ?? m.max_perm_level,
            });
            await loadMembers();
        } catch (e) {
            alertStore.showError(extractErrorMessage(e));
        }
    }

    async function removeMember(userId) {
        try {
            await appService.deleteAppMember(workspaceId.value, appId.value, userId);
            appMembers.value = appMembers.value.filter((m) => m.user_id !== userId);
        } catch (e) {
            alertStore.showError(extractErrorMessage(e));
        }
    }

    return {
        appMembers,
        membersLoading,
        memberSearch,
        memberSearchResults,
        loadMembers,
        searchWorkspaceMembers,
        addMember,
        updateMember,
        removeMember,
    };
}
