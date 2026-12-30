// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

import { computed, onUnmounted, ref, toValue, watch } from "vue";
import { useLatestRequest } from "@/composables/useLatestRequest";
import { t } from "@/i18n/index.js";
import { close, initialize, onProjectChange } from "@/js/websocket";
import formService from "@/services/formService";
import { useAlertStore } from "@/store/alerts";
import {
    calculationAnswers,
    defaultAnswers,
    fillableFormFields,
    formRequestError,
    formSubmitFields,
    invalidAnswerFields,
    missingRequiredFields,
    shownFormFields,
} from "@/utils/projects/forms";

const STATUS_BY_HTTP = {
    // The API's 401 handler already sends the user to the login page and back.
    401: "login",
    403: "forbidden",
    404: "not_found",
};

// live opens the app's websocket and closes it on unmount, so only a page
// outside the app shell, which has no connection of its own, may pass it.
// preview checks the answers but sends nothing. draft draws a form being
// built instead of loading token's.
export function usePublicForm(token, { live = false, preview = false, draft = null } = {}) {
    const alertStore = useAlertStore();

    const status = ref("loading");
    const loadError = ref("");
    const form = ref(null);
    const values = ref({});
    const honeypot = ref("");
    const fieldErrors = ref({});
    const submitError = ref("");
    const submitting = ref(false);
    const submitted = ref(false);
    const configChanged = ref(false);
    const closed = ref(false);
    const reloads = useLatestRequest();

    const fillable = computed(() => fillableFormFields(form.value?.fields));
    const fields = computed(() => shownFormFields(fillable.value, values.value));
    const answers = computed(() =>
        calculationAnswers(fields.value, values.value, form.value?.fields),
    );

    function failLoad(error) {
        status.value = STATUS_BY_HTTP[error?.response?.status] || "failed";
        loadError.value = formRequestError(error, t.value);
    }

    function show(data) {
        form.value = data;
        values.value = defaultAnswers(fillableFormFields(data.fields));
        status.value = "ready";
    }

    async function load() {
        const built = toValue(draft);

        if (built) {
            show(built);

            return;
        }

        status.value = "loading";
        try {
            const { data } = await formService.getPublicForm(toValue(token));

            show(data);
        } catch (error) {
            failLoad(error);
        }
    }

    async function reloadChanged() {
        const { isCurrent } = reloads.start();

        try {
            const { data } = await formService.getPublicForm(toValue(token));

            if (!isCurrent()) return;

            form.value = data;
            closed.value = false;
            configChanged.value = true;
            clearFilledErrors();
        } catch (error) {
            if (!isCurrent()) return;

            // A form switched off is only closed until it is switched back
            // on, so what was filled in stays to be sent then.
            if (error?.response?.status === 404) closed.value = true;
            else if (STATUS_BY_HTTP[error?.response?.status]) failLoad(error);
            else alertStore.showError(formRequestError(error, t.value));
        }
    }

    async function submit() {
        if (closed.value) return;

        submitError.value = "";

        const answerErrors = Object.entries(invalidAnswerFields(fields.value, values.value)).map(
            ([name, key]) => [name, t.value(key)],
        );
        const requiredErrors = missingRequiredFields(fields.value, values.value).map((name) => [
            name,
            t.value("common.error.required_field"),
        ]);

        fieldErrors.value = Object.fromEntries([...answerErrors, ...requiredErrors]);
        if (Object.keys(fieldErrors.value).length > 0) return;

        // The builder's preview shows what a sent form looks like without
        // adding a row to the table.
        if (preview) {
            submitted.value = true;

            return;
        }

        submitting.value = true;
        try {
            await formService.submitPublicForm(
                toValue(token),
                formSubmitFields(fields.value, values.value),
                honeypot.value,
            );
            submitted.value = true;
        } catch (error) {
            submitError.value = formRequestError(error, t.value);
        } finally {
            submitting.value = false;
        }
    }

    function clearFilledErrors() {
        if (Object.keys(fieldErrors.value).length === 0) return;

        const missing = new Set(missingRequiredFields(fields.value, values.value));
        const invalid = invalidAnswerFields(fields.value, values.value);

        fieldErrors.value = Object.fromEntries(
            Object.entries(fieldErrors.value).filter(
                ([name]) => missing.has(name) || invalid[name],
            ),
        );
    }

    function startOver() {
        values.value = defaultAnswers(fillable.value);
        fieldErrors.value = {};
        submitError.value = "";
        submitted.value = false;
        configChanged.value = false;
    }

    watch(
        values,
        () => {
            submitError.value = "";
            clearFilledErrors();
        },
        { deep: true },
    );

    if (live) {
        initialize();
        const stopProjectChange = onProjectChange((change) => {
            if (change.type === "FORM_CONFIG_CHANGED" && change.form_id === form.value?.id) {
                reloadChanged();
            }
        });

        onUnmounted(() => {
            stopProjectChange();
            close();
        });
    }

    load();

    return {
        status,
        loadError,
        form,
        fields,
        values,
        answers,
        honeypot,
        fieldErrors,
        submitError,
        submitting,
        submitted,
        configChanged,
        closed,
        load,
        submit,
        startOver,
    };
}
