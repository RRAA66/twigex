// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

import { ref, computed, watch } from "vue";

const DEFAULT_LIMIT = 50;

// normalizeLinkedSelection reads a linked-field value, which may be null, a
// single {id, name, ...} item or an array of them, into one shape every
// linked-field display reads from.
export function normalizeLinkedSelection(modelValue) {
    const items = !modelValue
        ? []
        : Array.isArray(modelValue)
          ? modelValue.filter(Boolean)
          : [modelValue];
    const ids = items.map((i) => (i && typeof i === "object" ? i.id : i));

    return {
        ids,
        items,
        isEmpty: items.length === 0,
        single: items[0] ?? null,
        multiple: items,
    };
}

// The paginated/searchable fetch-and-select state AppLinkedPicker.vue and
// PublicLinkedPicker.vue both own, down to the same stale-response guard via
// searchVersion. Left to each component: the template (virtual-scroll +
// infinite-scroll vs. a "load more" button, matching which context clips
// overflow), and the two small, real behavior differences below — not
// unified, since collapsing either would change what a caller currently
// does, not just where the code lives:
// - allowDeselectSingle: PublicLinkedPicker clears a single-select value by
//   clicking the same item again; AppLinkedPicker always replaces it.
// - onFetchError: PublicLinkedPicker surfaces a load-failed message; App
//   just empties the list.
// - searchDebounceMs: each kept its own pre-merge delay (300 default here,
//   matching AppLinkedPicker; PublicLinkedPicker passes 250).
//
// props must expose token, linkedId, singleSelect, modelValue; emit is the
// component's own defineEmits() return.
export function useLinkedPickerData(
    props,
    emit,
    fetchItems,
    {
        limit = DEFAULT_LIMIT,
        allowDeselectSingle = false,
        searchDebounceMs = 300,
        onFetchStart = () => {},
        onFetchError = () => {},
    } = {},
) {
    const search = ref("");
    const loading = ref(false);
    const loadingMore = ref(false);
    const items = ref([]);
    const total = ref(0);
    const page = ref(1);
    let searchVersion = 0;
    let searchTimer = null;

    const hasMore = computed(() => items.value.length < total.value);
    const selectedItems = computed(() => normalizeLinkedSelection(props.modelValue).multiple);
    const hasValue = computed(() => !normalizeLinkedSelection(props.modelValue).isEmpty);
    const singleLabel = computed(
        () => normalizeLinkedSelection(props.modelValue).single?.name || "",
    );

    function isSelected(id) {
        return selectedItems.value.some((i) => i.id === id);
    }

    async function fetchPage(pg, append = false) {
        if (!props.linkedId) return;
        const version = append ? searchVersion : ++searchVersion;

        onFetchStart();
        if (append) loadingMore.value = true;
        else loading.value = true;
        try {
            const res = await fetchItems(props.token, props.linkedId, search.value, pg, limit);

            if (version !== searchVersion && !append) return;
            if (append && version < searchVersion) return;
            const data = res.data || {};

            total.value = data.total || 0;
            page.value = pg;
            items.value = append ? [...items.value, ...(data.items || [])] : data.items || [];
        } catch (err) {
            if (!append) {
                items.value = [];
                total.value = 0;
            }

            onFetchError(err);
        } finally {
            loading.value = false;
            loadingMore.value = false;
        }
    }

    watch(search, () => {
        clearTimeout(searchTimer);
        searchTimer = setTimeout(() => fetchPage(1, false), searchDebounceMs);
    });

    function select(item) {
        if (props.singleSelect) {
            const deselect = allowDeselectSingle && props.modelValue?.id === item.id;

            emit("update:modelValue", deselect ? null : item);
        } else {
            const current = Array.isArray(props.modelValue) ? [...props.modelValue] : [];
            const idx = current.findIndex((i) => i.id === item.id);

            if (idx === -1) {
                emit("update:modelValue", [...current, item]);
            } else {
                current.splice(idx, 1);
                emit("update:modelValue", current);
            }
        }
    }

    return {
        search,
        loading,
        loadingMore,
        items,
        total,
        page,
        hasMore,
        selectedItems,
        hasValue,
        singleLabel,
        isSelected,
        fetchPage,
        select,
    };
}
