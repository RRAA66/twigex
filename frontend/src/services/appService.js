// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

import axios from "./api";

const appService = {
    getTableFieldsForApp(workspaceId, tableId) {
        return axios.get(`/workspaces/${workspaceId}/apps/table-fields/${tableId}`);
    },

    getTableRules(workspaceId, tableId) {
        return axios.get(`/workspaces/${workspaceId}/table/${tableId}/rules`);
    },

    getRollupSources(workspaceId, tableId) {
        return axios.get(`/workspaces/${workspaceId}/table/${tableId}/rollup-sources`);
    },

    saveTableRules(workspaceId, tableId, rules) {
        return axios.put(`/workspaces/${workspaceId}/table/${tableId}/rules`, rules);
    },

    previewSetField(workspaceId, tableId, rule) {
        return axios.post(
            `/workspaces/${workspaceId}/table/${tableId}/rules/set-field-preview`,
            rule,
        );
    },

    previewLines(workspaceId, tableId, data) {
        return axios.post(`/workspaces/${workspaceId}/table/${tableId}/lines/preview`, data);
    },

    convertLines(workspaceId, tableId, data) {
        return axios.post(`/workspaces/${workspaceId}/table/${tableId}/lines/convert`, data);
    },

    unmarkLines(workspaceId, tableId) {
        return axios.post(`/workspaces/${workspaceId}/table/${tableId}/lines/unmark`);
    },

    getDocumentState(workspaceId, tableId, taskId) {
        return axios.get(`/workspaces/${workspaceId}/table/${tableId}/task/${taskId}/document`);
    },

    amendDocument(workspaceId, tableId, taskId) {
        return axios.post(
            `/workspaces/${workspaceId}/table/${tableId}/task/${taskId}/document/amend`,
        );
    },

    moveDocument(workspaceId, tableId, taskId, move) {
        return axios.post(
            `/workspaces/${workspaceId}/table/${tableId}/task/${taskId}/document/${move}`,
        );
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

    getSessionDetail(workspaceId, appId, sessionId) {
        return axios.get(`/workspaces/${workspaceId}/apps/${appId}/sessions/${sessionId}/detail`);
    },

    getPublicLinkedItems(token, tableId, search = "", page = 1, limit = 50) {
        const params = { page, limit };

        if (search) params.search = search;

        return axios.get(`/apps/public/${token}/linked/${tableId}`, { params });
    },

    getPublicApp(token) {
        return axios.get(`/apps/public/${token}`);
    },

    getMyAppSubmissions(token) {
        return axios.get(`/apps/public/${token}/my-submissions`);
    },

    getMyAppSubmission(token, sessionId) {
        return axios.get(`/apps/public/${token}/my-submissions/${sessionId}`);
    },

    submitPublicApp(token, body) {
        return axios.post(`/apps/public/${token}/submit`, body);
    },

    getPublicAppListSection(token, sectionId, page = 1, limit = 15, search = "") {
        const params = { page, limit };

        if (search) params.search = search;

        return axios.get(`/apps/public/${token}/list/${sectionId}`, { params });
    },

    setAppImage(workspaceId, appId, kind, file) {
        const data = new FormData();

        data.append("file", file);

        return axios.post(`/workspaces/${workspaceId}/apps/${appId}/images/${kind}`, data, {
            headers: { "Content-Type": "multipart/form-data" },
        });
    },

    removeAppImage(workspaceId, appId, kind) {
        return axios.delete(`/workspaces/${workspaceId}/apps/${appId}/images/${kind}`);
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
