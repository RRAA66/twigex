// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

import axios from "./api";

const formService = {
    getForms(workspaceId, tableId) {
        return axios.get(`/workspaces/${workspaceId}/table/${tableId}/forms`);
    },

    createForm(workspaceId, tableId, form, fields) {
        return axios.post(`/workspaces/${workspaceId}/table/${tableId}/forms`, { form, fields });
    },

    getForm(workspaceId, tableId, formId) {
        return axios.get(`/workspaces/${workspaceId}/table/${tableId}/forms/${formId}`);
    },

    updateForm(workspaceId, tableId, formId, form, fields) {
        return axios.put(`/workspaces/${workspaceId}/table/${tableId}/forms/${formId}`, {
            form,
            fields,
        });
    },

    deleteForm(workspaceId, tableId, formId) {
        return axios.delete(`/workspaces/${workspaceId}/table/${tableId}/forms/${formId}`);
    },

    getSubmissions(workspaceId, tableId, formId) {
        return axios.get(`/workspaces/${workspaceId}/table/${tableId}/forms/${formId}/submissions`);
    },

    getPublicForm(token) {
        return axios.get(`/public/forms/${token}`);
    },

    getPublicLinkedItems(token, tableId, page = 1, limit = 50, search = "") {
        const params = { page, limit };

        if (search) params.search = search;

        return axios.get(`/public/forms/${token}/linked/${tableId}`, { params });
    },

    submitPublicForm(token, fields, submittedBy, honeypot = "") {
        return axios.post(`/public/forms/${token}/submit`, {
            fields,
            submitted_by: submittedBy,
            honeypot,
        });
    },

    uploadPublicFormFiles(token, files) {
        const fd = new FormData();

        for (const file of files) {
            fd.append("files", file);
        }

        return axios.post(`/public/forms/${token}/files`, fd, {
            headers: { "Content-Type": "multipart/form-data" },
        });
    },

    uploadFormImage(workspaceId, tableId, formId, file) {
        const fd = new FormData();

        fd.append("file", file);

        return axios.post(
            `/workspaces/${workspaceId}/table/${tableId}/forms/${formId}/upload-image`,
            fd,
            {
                headers: { "Content-Type": "multipart/form-data" },
            },
        );
    },
};

export default formService;
