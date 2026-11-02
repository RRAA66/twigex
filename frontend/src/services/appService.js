// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

import axios from "./api";

const appService = {
    getTableFieldsForApp(workspaceId, tableId) {
        return axios.get(`/workspaces/${workspaceId}/apps/table-fields/${tableId}`);
    },

    getAllTablesForUser(workspaceId) {
        return axios.get(`/workspaces/${workspaceId}/apps/all-tables`);
    },

    getWorkspaceApps(workspaceId) {
        return axios.get(`/workspaces/${workspaceId}/apps`);
    },

    createWorkspaceApp(workspaceId, data) {
        return axios.post(`/workspaces/${workspaceId}/apps`, data);
    },

    getWorkspaceApp(workspaceId, appId) {
        return axios.get(`/workspaces/${workspaceId}/apps/${appId}`);
    },

    updateWorkspaceApp(workspaceId, appId, data) {
        return axios.put(`/workspaces/${workspaceId}/apps/${appId}`, data);
    },

    deleteWorkspaceApp(workspaceId, appId) {
        return axios.delete(`/workspaces/${workspaceId}/apps/${appId}`);
    },

    getAppSessions(workspaceId, appId, params = {}) {
        return axios.get(`/workspaces/${workspaceId}/apps/${appId}/sessions`, { params });
    },

    exportAppSessionsCSV(workspaceId, appId) {
        return axios.get(`/workspaces/${workspaceId}/apps/${appId}/sessions/export`, {
            responseType: "blob",
        });
    },

    getSessionDetail(workspaceId, appId, sessionId) {
        return axios.get(`/workspaces/${workspaceId}/apps/${appId}/sessions/${sessionId}/detail`);
    },

    getAppMembers(workspaceId, appId) {
        return axios.get(`/workspaces/${workspaceId}/apps/${appId}/members`);
    },

    addAppMember(workspaceId, appId, data) {
        return axios.post(`/workspaces/${workspaceId}/apps/${appId}/members`, data);
    },

    deleteAppMember(workspaceId, appId, userId) {
        return axios.delete(`/workspaces/${workspaceId}/apps/${appId}/members/${userId}`);
    },

    getPublicLinkedItems(token, tableId, search = "", page = 1, limit = 50) {
        const params = { page, limit };

        if (search) params.search = search;

        return axios.get(`/apps/public/${token}/linked/${tableId}`, { params });
    },

    getPublicApp(token) {
        return axios.get(`/apps/public/${token}`);
    },

    submitPublicApp(token, body) {
        return axios.post(`/apps/public/${token}/submit`, body);
    },

    getPublicAppListSection(token, sectionId, page = 1, limit = 15, search = "") {
        const params = { page, limit };

        if (search) params.search = search;

        return axios.get(`/apps/public/${token}/list/${sectionId}`, { params });
    },

    uploadPublicAppFiles(token, files) {
        const fd = new FormData();

        for (const file of files) {
            fd.append("files", file);
        }

        return axios.post(`/apps/public/${token}/files`, fd, {
            headers: { "Content-Type": "multipart/form-data" },
        });
    },
};

export default appService;
