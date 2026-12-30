// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

import { useShownFilter } from "@/composables/projects/useShownFilter";
import { normalizeTaskRow, clearReferences, refreshEmbedded } from "@/utils/projects/rows";

// As many rows as the grid asks the server for per page.
const GRID_PAGE_ROWS = 100;

// taskChanges applies changes to a table's tasks: rows created, changed or
// deleted, on the grid page shown and as cards on the board.
export function taskChanges(ctx) {
    const {
        route,
        workspaceStore,
        userStore,
        getSelectedItem,
        tableData,
        tableHeaders,
        taskLists,
        selectedView,
        workspaceTables,
        reloadTable,
    } = ctx;

    function addTaskToKanbanView(processedTask) {
        const view = selectedView.value;

        if (!view || view.view_type !== "kanban") return;

        try {
            const orderConfig =
                typeof view.order === "string" ? JSON.parse(view.order) : view.order;
            const kanbanField = orderConfig.section;

            if (!kanbanField) return;

            const taskKanbanValue = processedTask[kanbanField];
            const kanbanValueId = taskKanbanValue?.id || taskKanbanValue;

            let targetColumn = taskLists.value.find(
                (column) => String(column.id) === String(kanbanValueId),
            );

            if (!targetColumn && (kanbanValueId === null || kanbanValueId === undefined)) {
                targetColumn = taskLists.value.find((column) => String(column.id) === "0");
            }

            if (!targetColumn && taskLists.value.length > 0) {
                targetColumn = taskLists.value[0];
            }

            if (targetColumn) {
                // Check if task already exists in this column
                const taskExists = targetColumn.tasks.some(
                    (t) => String(t.id) === String(processedTask.id),
                );

                if (!taskExists) {
                    targetColumn.tasks.push(processedTask);
                    targetColumn.totalCount = (targetColumn.totalCount || 0) + 1;

                    if (Array.isArray(targetColumn.order)) {
                        targetColumn.order.push({ id: processedTask.id });
                    }
                }
            }
        } catch (error) {
            console.error("Error adding task to Kanban view:", error);
        }
    }

    function kanbanColumnId(task) {
        const view = selectedView.value;

        if (!view || view.view_type !== "kanban") return null;
        try {
            const order = typeof view.order === "string" ? JSON.parse(view.order) : view.order;
            const value = order?.section ? task[order.section] : null;

            return value && typeof value === "object" ? value.id : value;
        } catch {
            return null;
        }
    }

    function placeKanbanCard(task, created) {
        const view = selectedView.value;

        if (!view || view.view_type !== "kanban") return;
        const target = String(kanbanColumnId(task) ?? "0");
        let found = false;

        for (const column of taskLists.value) {
            const idx = (column.tasks || []).findIndex((t) => String(t.id) === String(task.id));

            if (idx === -1) continue;
            if (String(column.id) === target) {
                column.tasks.splice(idx, 1, { ...column.tasks[idx], ...task });

                return;
            }

            column.tasks.splice(idx, 1);
            column.totalCount = Math.max(0, (column.totalCount || 0) - 1);
            if (Array.isArray(column.order)) {
                column.order = column.order.filter((o) => String(o.id) !== String(task.id));
            }

            found = true;
            break;
        }

        if (found || created) addTaskToKanbanView(task);
    }

    function removeKanbanCard(taskId) {
        for (const column of taskLists.value) {
            if (Array.isArray(column.tasks)) {
                const before = column.tasks.length;

                column.tasks = column.tasks.filter((t) => String(t.id) !== String(taskId));
                if (column.tasks.length < before) {
                    column.totalCount = Math.max(0, (column.totalCount || 0) - 1);
                }
            }

            if (Array.isArray(column.order)) {
                column.order = column.order.filter((o) => String(o.id) !== String(taskId));
            }
        }
    }

    // Only option tables are cached with all their rows. A task table's cached
    // copy has none, so a change to it is not added there: that would collect
    // every task changed during the session into a list that is no table's rows.
    function patchCachedOptions(tableId, patch) {
        const id = String(tableId);
        const table = workspaceTables.value.find((t) => String(t.id) === id);

        if (!table?.single_select || !Array.isArray(table.data_base)) return;
        const rows = patch(table.data_base);

        if (rows === table.data_base) return;
        workspaceTables.value = workspaceTables.value.map((t) =>
            String(t.id) === id ? { ...t, data_base: rows } : t,
        );
    }

    // The grid shows one page of tasks. Someone else's new task joins it only on
    // the first page, or when it is a subtask of a task the page shows; on any
    // other page it would not be where the next load puts it.
    function belongsOnShownPage(task) {
        const parent = task.parent_task_id ? String(task.parent_task_id) : "";

        if (parent && parent !== String(task.id)) {
            return tableData.value.some((t) => String(t.id) === parent);
        }

        return route.name !== "grid-view" || workspaceStore.gridPage === 1;
    }

    // The change this tab made comes back as its own and is skipped, so the task
    // from the New task dialog is placed here. A board places it itself, since it
    // shows a card's options by name and keeps where the card sits.
    function onTaskCreated({ item, headers, open }) {
        if (selectedView.value?.view_type === "kanban") {
            workspaceStore.announceCreatedTask(item);
        } else {
            applyTaskRow(route.params.tid, item, false, true);
        }

        if (open) {
            workspaceStore.setFullViewHeaders(headers || tableHeaders.value);
            workspaceStore.setTableID(route.params.tid);
            workspaceStore.setSelectedItem(item);
            workspaceStore.setFullTask(true);
        }
    }

    // A change in another table, such as an option renamed in its dialog, is
    // shown inside the rows and the open record that hold it. This tab's own
    // change is shown in place, as the grid's save may still hold one of the
    // rows, such as a line whose parent the save changed.
    function showEmbeddedChange(tableId, task, own = false) {
        const selected = getSelectedItem.value;
        const rows = refreshEmbedded(
            tableData.value,
            tableHeaders.value,
            tableId,
            task,
            workspaceTables.value,
        );

        if (own) {
            patchShownInPlace(rows);
        } else {
            tableData.value = rows;
        }

        if (!selected) return;

        const [refreshed] = refreshEmbedded(
            [selected],
            tableHeaders.value,
            tableId,
            task,
            workspaceTables.value,
        );

        if (refreshed !== selected) workspaceStore.setSelectedItem(refreshed);
    }

    // The tab that made a change already shows it, so its own changes only
    // refresh the cached option tables. The grid holds one page, so an update
    // touches rows already shown, a new task is added, and one that has come to
    // match the filter is read with the page.
    function applyTaskRow(tableId, row, own, created) {
        const table = workspaceTables.value.find((t) => String(t.id) === String(tableId));
        const task = table?.headers?.length ? normalizeTaskRow(row, table.headers) : row;

        // An option table's status type and colour are not among its headers, so
        // they are kept from the row, or the cached options would keep old ones.
        for (const key of ["status_type", "color"]) {
            if (key in row && !(key in task)) task[key] = row[key];
        }

        // A teammate may assign someone this tab has not loaded yet.
        const userIds = (table?.headers || [])
            .filter(
                (h) =>
                    ["assignee", "default_assignee"].includes(h.header_usage) ||
                    h.name === "created_by",
            )
            .map((h) => task[h.name])
            .filter((id) => typeof id === "string" && id);

        if (userIds.length) userStore.ensureUsers(userIds);

        patchCachedOptions(tableId, (rows) => {
            const i = rows.findIndex((r) => String(r.id) === String(task.id));

            return i === -1
                ? rows.concat(task)
                : rows.map((r, j) => (j === i ? { ...r, ...task } : r));
        });
        if (own) {
            if (String(tableId) !== String(route.params.tid))
                showEmbeddedChange(tableId, task, true);

            reloadIfSortedFieldChanged(tableId, task, true);
            applyOwnCalculations(tableId, task);

            return;
        }

        const selected = getSelectedItem.value;

        if (String(tableId) !== String(route.params.tid)) {
            showEmbeddedChange(tableId, task);

            return;
        }

        if (selected && String(selected.id) === String(task.id)) {
            workspaceStore.setSelectedItem({ ...selected, ...task });
        }

        applyShownTask(tableId, task, created);
    }

    // This tab's own save answers with the fields it changed, but a lookup or
    // rollup through a link it picked, or a value the table's rules fetch
    // through it, is only worked out for the event. Only calculations and
    // read-only fields are taken from it, as nobody here types into them. The
    // panel may show a record of a linked table, and a calculation over a
    // calculation there is only right once the server has worked it out.
    function applyOwnCalculations(tableId, task) {
        // A name is the rule's only while the row has none of its own.
        const calculationsOf = (headers, shown) =>
            Object.fromEntries(
                (headers || [])
                    .filter(
                        (h) =>
                            (h.header_usage === "calculations" ||
                                h.read_only ||
                                (h.named_by_rule && !shown?.[h.name])) &&
                            h.name in task,
                    )
                    .map((h) => [h.name, task[h.name]]),
            );

        const shownHere = String(tableId) === String(route.params.tid);

        if (shownHere) {
            const row = tableData.value.find((t) => String(t.id) === String(task.id));

            // In place: the grid's save still holds this row and writes the typed
            // value into it when the save answers, which may be after this event.
            if (row) {
                Object.assign(row, calculationsOf(tableHeaders.value, row));
                workspaceStore.markRowPatched(row.id);
            }
        }

        const selected = getSelectedItem.value;
        const panelTableId = workspaceStore.getTableID || route.params.tid;

        if (!selected || String(selected.id) !== String(task.id)) return;
        if (!shownHere && String(panelTableId) !== String(tableId)) return;
        const patch = calculationsOf(
            shownHere ? tableHeaders.value : workspaceStore.getFullViewHeaders,
            selected,
        );

        if (Object.keys(patch).length) workspaceStore.setSelectedItem({ ...selected, ...patch });
    }

    // The server sorts the rows across pages, so a change to a field the grid
    // is sorted on reads the shown page again rather than moving the row in it.
    // This tab's own save may have put its value in the row before its event
    // arrives, so for its own change the field being present is enough.
    function reloadIfSortedFieldChanged(tableId, task, own = false) {
        if (String(tableId) !== String(route.params.tid) || route.name !== "grid-view") return;
        if (!workspaceStore.getSortActive) return;
        const row = tableData.value.find((t) => String(t.id) === String(task.id));

        if (!row) return;
        const moved = (workspaceStore.getSortOptions || []).some(
            ({ field }) =>
                field &&
                field in task &&
                (own || JSON.stringify(row[field]) !== JSON.stringify(task[field])),
        );

        if (moved) reloadTable(tableId);
    }

    // A row of another page whose sorted field changes may move onto the page
    // shown, or push one of its rows off it.
    const changesSortedField = (task) =>
        workspaceStore.getSortActive &&
        (workspaceStore.getSortOptions || []).some(({ field }) => field && field in task);

    // Only the server knows where a sort puts a new row among the pages; a
    // subtask still goes under its parent.
    const placedBySort = (task) =>
        route.name === "grid-view" &&
        workspaceStore.getSortActive &&
        (!task.parent_task_id || String(task.parent_task_id) === String(task.id));

    // A row added to or taken from an earlier page shifts every later one.
    const showsLaterPage = () => route.name === "grid-view" && workspaceStore.gridPage > 1;

    // A full page takes its next row from the page after it when one leaves.
    const refillsShownPage = (rowsBefore) =>
        route.name === "grid-view" && rowsBefore >= GRID_PAGE_ROWS;

    const shownFilter = useShownFilter();
    const matchesShownFilter = (tableId, taskId) =>
        shownFilter.matchesShownFilter(route.params.id, tableId, taskId);

    // Changes to a task are applied once its latest filter check answers,
    // together, so an earlier answer cannot undo a later change.
    const pendingShownTasks = new Map();

    async function applyShownTask(tableId, changed, isNew) {
        const key = `${tableId}:${changed.id}`;
        const pending = pendingShownTasks.get(key);
        const entry = {
            task: { ...pending?.task, ...changed },
            created: Boolean(pending?.created || isNew),
        };

        pendingShownTasks.set(key, entry);

        const matches = await matchesShownFilter(tableId, changed.id);

        if (pendingShownTasks.get(key) !== entry) return;
        pendingShownTasks.delete(key);
        if (String(route.params.tid) !== String(tableId)) return;

        const { task, created } = entry;

        const i = tableData.value.findIndex((t) => String(t.id) === String(task.id));
        const merged = i === -1 ? task : { ...tableData.value[i], ...task };

        // Under a filter, a change can move a task in or out of the total even
        // when it is not on the page shown, and a task off the page changes
        // the footer's totals unseen.
        if (created || i === -1 || workspaceStore.getFilterActive)
            workspaceStore.bumpGridCountToken();

        if (!matches) {
            if (i !== -1) tableData.value = tableData.value.filter((_, j) => j !== i);
            removeKanbanCard(task.id);

            return;
        }

        if (i !== -1) {
            reloadIfSortedFieldChanged(tableId, task);
            tableData.value = tableData.value.map((t, j) => (j === i ? merged : t));
        } else if (created && belongsOnShownPage(merged) && !placedBySort(merged)) {
            tableData.value = [...tableData.value, merged];
        } else if (created && (showsLaterPage() || placedBySort(merged))) {
            reloadTable(tableId);
        } else if (
            !created &&
            route.name === "grid-view" &&
            (belongsOnShownPage(merged) || changesSortedField(task))
        ) {
            reloadTable(tableId);
        }

        placeKanbanCard(merged, created);
    }

    function patchShownInPlace(next) {
        const shown = tableData.value;

        next.forEach((row, i) => {
            if (row === shown[i]) return;
            Object.assign(shown[i], row);
            workspaceStore.markRowPatched(row.id);
        });
    }

    // This tab's own delete has already taken the task off the page it was
    // on, but rows shown here may still link to it. They are patched in place,
    // as the grid's save may hold one of them.
    function clearOwnReferences(taskId, isOption) {
        patchShownInPlace(clearReferences(tableData.value, taskId, { isOption }));
    }

    function removeTaskRow(tableId, taskId, isOption, own) {
        patchCachedOptions(tableId, (rows) => {
            const next = rows.filter((r) => String(r.id) !== String(taskId));

            return next.length === rows.length ? rows : next;
        });

        const selected = getSelectedItem.value;

        if (selected) {
            const [cleared] = clearReferences([selected], taskId, { isOption });

            if (cleared !== selected) workspaceStore.setSelectedItem(cleared);
        }

        const shownHere = String(tableId) === String(route.params.tid);

        if (own) {
            const refill = shownHere && refillsShownPage(tableData.value.length + 1);

            clearOwnReferences(taskId, isOption);
            if (refill) reloadTable(tableId);

            return;
        }

        let rows = tableData.value;

        if (shownHere) {
            const refill = showsLaterPage() || refillsShownPage(rows.length);

            rows = rows.filter((t) => String(t.id) !== String(taskId));
            removeKanbanCard(taskId);
            workspaceStore.bumpGridCountToken();
            if (refill) reloadTable(tableId);
        }

        tableData.value = clearReferences(rows, taskId, { isOption });
    }

    return {
        addTaskToKanbanView,
        kanbanColumnId,
        placeKanbanCard,
        removeKanbanCard,
        patchCachedOptions,
        belongsOnShownPage,
        showsLaterPage,
        onTaskCreated,
        applyTaskRow,
        applyShownTask,
        removeTaskRow,
    };
}
