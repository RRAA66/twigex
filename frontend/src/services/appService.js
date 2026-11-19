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
};

export default appService;
