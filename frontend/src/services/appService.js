// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

import axios from "./api";

const appService = {
    previewSetField(workspaceId, tableId, rule) {
        return axios.post(
            `/workspaces/${workspaceId}/table/${tableId}/rules/set-field-preview`,
            rule,
        );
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
};

export default appService;
