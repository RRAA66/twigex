# Style Consistency Fix Plan — form-view-move / app-builder-move

Implementation plan derived from `STYLE_CONSISTENCY_AUDIT_PLAN.md` (local-only,
gitignored — the full inventory of findings lives there). This file is the
ordered, buildable task list; it is tracked in git so the work is visible on
the branch as it lands.

## Guiding principle

Reuse the existing tailwindui baseline first: `BaseButton.vue` for every
button, `BaseSelect.vue`'s dropdown chrome for anything that is conceptually a
select/combobox, and the two legitimate input tiers (dialog input string /
`InlineEditInput.vue`'s grid-cell string) for everything else. Where a
component's layout genuinely cannot take the shared component as-is (for
example a trigger that must show a chip list inline), match the baseline's
classes by hand rather than reusing the component, and prefer the simplest
change that removes the inconsistency over a new abstraction. Don't
restructure a component beyond its styling to force a fit.

Each task below is its own commit, verified independently (`npx eslint`,
`npx prettier --check`, `npx vite build`, `npx vitest run`, plus a live
Playwright check for anything visually load-bearing) before moving to the
next. Order matches the audit's "fix first" ranking — most jarring,
highest-visibility first.

## Tasks

### 1. `AppSectionFieldInput.vue` — match `InlineEditInput.vue`'s cell style

Replace `.rep-cell-input`'s hand-rolled CSS (`border: 1px solid #e5e7eb;
padding: 0.2rem 0.4rem; font-size: 0.8rem`, box-shadow focus) with
`InlineEditInput.vue`'s actual class string (`h-[34px] ... px-2 text-[13px]
... ring-1 ring-inset ring-gray-300 ... focus:ring-2 focus:ring-inset
focus:ring-indigo-600`), adapted to this component's layout (table cell,
possibly without the negative-margin trick `InlineEditInput` uses, since that
assumes a different parent). Goal: a repeating-section cell and a grid cell
are visually the same control.

### 2. Picker trigger unification (5 components)

`FormDatePicker.vue`, `FormMasterLinkPicker.vue`, `FormMemberPicker.vue`,
`PublicLinkedPicker.vue`, `AppBuilder/AppLinkedPicker.vue`. Two sub-problems,
can be one commit each or combined if the diff stays readable:

- Trigger chrome: `FormMasterLinkPicker`/`AppLinkedPicker` use a
  `border-bottom`-only underline; `FormMemberPicker`/`PublicLinkedPicker` use
  a full bordered box. Converge all five on the full-box treatment (matches
  `BaseSelect.vue`'s closed-state look: `ring-1 ring-inset ring-gray-300`,
  `rounded-md`), since that's the one already used by more of the five and
  reads as a normal form control rather than a bare text line.
  `FormDatePicker.vue` already needs its own check — confirm which camp it's
  currently in before changing it.
- Chip styling: standardize on one corner-radius/font-size convention across
  `.ml-tag` and `.plp-chip` — pick the pill (`border-radius: 999px`) variant
  since it's already shared between two of the five, and use `text-xs`
  instead of the off-scale `0.75rem`/`0.8rem` values.
- `PublicLinkedPicker.vue` and `AppLinkedPicker.vue` are near-duplicates that
  already drifted from each other; fixing both by hand risks a third drift.
  After this task, flag (don't yet act on) whether they should become one
  shared component — that's a reuse question, not a styling one, and belongs
  with the dedup work from earlier in this engagement, not this plan.

### 3. `AppBuilderView.vue` — collapse three indigo focus shades to one

Replace every `focus:ring-indigo-400` and `focus:ring-indigo-500` in this
file with `focus:ring-indigo-600` (lines flagged in the audit: 99, 726, 748,
1242, 1335, 1346, 1408), and align each `focus:ring-1` to `focus:ring-2
focus:ring-inset` to match the baseline focus treatment exactly, not just the
color. Cheapest task on the list, highest visibility-to-effort ratio — do
this right after task 1 if task 2 is taking longer, order between 1 and 2 is
not load-bearing.

### 4. `AppBuilderView.vue` — buttons through `BaseButton`

Replace the hand-copied primary/secondary button classes (lines 18, 76, and
the various `text-xs`/`px-3 py-1` action buttons at 766, 772, 778, 1209,
1223) with actual `BaseButton` usages at the matching size (`small` for the
compact action buttons, `medium` for the primary "add/edit app" actions).
This is a larger diff than task 3 because it changes markup, not just
classes — keep it a separate commit from task 3's pure class swap.

### 5. `FormFieldInput.vue` — `.ffi-input` onto the baseline ring system

Replace `.ffi-input`'s flat-border + box-shadow focus (`border: 1px solid
#d1d5db`, `focus { border-color: #6366f1; box-shadow: 0 0 0 1px #6366f1 }`)
with the baseline dialog-input string. This is the most-rendered input in the
whole feature (every form field, in both the builder preview and wherever
else this component is reused), so verify live in the form builder after the
change, not just via the automated suite. `.ffi-checkbox` (18px → `h-4 w-4`)
and `.ffi-file-btn`'s `#dadce0` border (→ `border-gray-300`) are small
follow-ups in the same commit since they're in the same file and trivial.

### 6. `FormView.vue` — replace the hand-rolled `<style scoped>` block

The largest task. Work section by section rather than as one diff:
- `.tab-btn` → `BaseButton` small, or the closest existing tab-strip pattern
  elsewhere in the app if one exists (check `TopNavigation.vue` before
  inventing one).
- `.btn-save`/`.btn-group-primary`, `.btn-share`/`.btn-group-secondary` →
  `BaseButton` primary/secondary.
- `.form-name-large`/`.form-desc` → keep the bespoke large-title treatment
  (defensible for a form's own title) but move the font sizes onto the
  `text-xs`/`sm`/`base`/`lg` scale instead of arbitrary rem values, and drop
  the underline-focus style in favor of the baseline ring (or a deliberately
  larger ring-only variant, not a new focus language).
- `.fv-panel-input` → the baseline dialog-input string (this is a
  property-editing surface, same tier as any other dialog input).
- `.settings-label` → `text-sm` to match `BaseSelect.vue`'s label convention.
- `.btn-copy`/`.btn-close-modal`/the blue "Copy Link" treatment → drop the
  out-of-palette blue; use `BaseButton` soft or secondary (indigo-accented)
  instead.
- Line 685's already-correct baseline string is the reference point for
  everything else in this file — it proves the convention was known.

Split into multiple commits if the diff grows past a few hundred lines
(expected, given 700+ lines of scoped CSS to remove) — e.g. one commit for
buttons, one for inputs/labels, one for the blue-accent removal.

### 7. Remaining lower-visibility items (one commit, mechanical)

- `ConditionValueInput.vue`: swap `border border-gray-200 ... focus:ring-1
  focus:ring-indigo-400 text-xs` for the baseline string used in
  `FilterRow.vue:352` for the equivalent condition-value field.
- `SectionCard.vue`: `focus:ring-1 focus:ring-indigo-400` → `focus:ring-2
  focus:ring-indigo-600` (lines 153, plus the two checkbox instances at 135,
  461 — also bump `h-3.5 w-3.5` to `h-4 w-4` there); the vertical/table
  layout toggle's `border-indigo-400` → `border-indigo-600`.
- Picker/placeholder `font-size: 0.9rem` instances → `text-sm`.

## Verification discipline (every task)

1. `npx eslint <changed files>` and `npx prettier --check <changed files>`.
2. `npx vite build` (then `rm -rf dist`) and `npx vitest run` — full suite,
   not just changed-file tests.
3. For tasks 1, 2, 5, and 6 (anything touching a control rendered constantly
   while building a form/app), a live check against the running dev server:
   open the affected view, compare the changed control side-by-side with its
   baseline counterpart (e.g. a grid cell next to a repeating-section cell),
   screenshot both.
4. One commit per task as listed above; no AI-attribution trailer, per
   AGENTS.md.

## Out of scope here

- Whether the five picker components (or the `PublicLinkedPicker`/
  `AppLinkedPicker` near-duplicate pair specifically) should be consolidated
  into fewer components is a reuse/dedup question, not a styling one — noted
  in task 2 but not acted on in this plan.
- No behavior changes. Every task above is CSS/class-only; if a fix turns out
  to require a markup restructure beyond swapping classes for an existing
  component, stop and flag it rather than expanding scope mid-task.
