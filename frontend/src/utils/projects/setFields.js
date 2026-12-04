// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

import { coerceDate } from "./dateCoercion";
import { dateText } from "./expressionParser";
import { evaluateFormulaForRow } from "./formulas";

// ruleDay is the day a set-field rule stores, as ruleDay on the server: a
// date, or text that starts as a date field's value does, as YYYY-MM-DD;
// anything else is no day, "".
export function ruleDay(value) {
    let d = null;

    if (value instanceof Date) d = value;
    else if (typeof value === "string" && /^\d{4}-\d{2}-\d{2}/.test(value.trim())) {
        d = coerceDate(value);
    }

    if (!d || Number.isNaN(d.getTime())) return "";
    const year = d.getFullYear();

    if (year < 1000 || year > 9999) return "";

    return dateText(d).slice(0, 10);
}

// setFieldDay works a set-field rule's formula out for a row that holds its
// values by internal name.
export function setFieldDay(formula, row, headers) {
    return ruleDay(evaluateFormulaForRow({ formula }, row, headers));
}
