// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

import axios from "./api";

const automationService = {
    list(workspaceId, params) {
        return axios.get(`/workspaces/${workspaceId}/automations`, { params });
    },

    get(workspaceId, id) {
        return axios.get(`/workspaces/${workspaceId}/automations/${id}`);
    },

    save(workspaceId, automation) {
        if (automation.id) {
            return axios.put(`/workspaces/${workspaceId}/automations/${automation.id}`, automation);
        }

        return axios.post(`/workspaces/${workspaceId}/automations`, automation);
    },

    setState(workspaceId, id, state) {
        return axios.post(`/workspaces/${workspaceId}/automations/${id}/state`, { state });
    },

    remove(workspaceId, id) {
        return axios.delete(`/workspaces/${workspaceId}/automations/${id}`);
    },

    runs(workspaceId, id, params) {
        return axios.get(`/workspaces/${workspaceId}/automations/${id}/runs`, { params });
    },

    retryRun(workspaceId, id, runId) {
        return axios.post(`/workspaces/${workspaceId}/automations/${id}/runs/${runId}/retry`);
    },

    takeOver(workspaceId, id) {
        return axios.post(`/workspaces/${workspaceId}/automations/${id}/take-over`);
    },

    activity(workspaceId, id, params) {
        return axios.get(`/workspaces/${workspaceId}/automations/${id}/activity`, { params });
    },

    channels(workspaceId, q) {
        return axios.get(`/workspaces/${workspaceId}/automations/channels`, { params: { q } });
    },

    channel(id) {
        return axios.get(`/channels/${id}`);
    },

    check(workspaceId, automation) {
        return axios.post(`/workspaces/${workspaceId}/automations/check`, automation);
    },

    test(workspaceId, automation, rowId, send = false) {
        return axios.post(`/workspaces/${workspaceId}/automations/test`, {
            automation,
            row_id: rowId,
            send,
        });
    },
};

export default automationService;
