---
id: TASK-40
title: 'Add Implementation, Design, and Spec tabs to the repository page'
status: Done
assignee:
  - '@opencode'
created_date: '2026-12-07 11:22'
updated_date: '2026-12-07 11:25'
labels:
  - ui
  - frontend
dependencies: []
references:
  - web/src/repositories/repository.controller.ts
  - web/views/repository.ejs
  - web/public/styles.css
modified_files:
  - web/src/repositories/repository.controller.ts
  - web/views/repository.ejs
  - web/public/styles.css
  - web/src/repositories/repository.controller.spec.ts
type: feature
ordinal: 55000
---

## Description

<!-- SECTION:DESCRIPTION:BEGIN -->
The per-repository page currently presents only task implementations. Operators need the repository view to separate work state from design and specification material that will be added later, so the page should reserve an Implementation tab for the existing lifecycle view and empty Design and Spec tabs now. Reserving the structure now keeps the page navigation stable when those documents arrive.
<!-- SECTION:DESCRIPTION:END -->

## Acceptance Criteria
<!-- AC:BEGIN -->
- [x] #1 The /repositories/:project page presents Implementation, Design, and Spec tabs, with Implementation selected by default
- [x] #2 The Implementation tab shows the existing lifecycle implementation content and page states unchanged
- [x] #3 The Design and Spec tabs render an explicit empty placeholder without reading implementation rows
- [x] #4 Tab selection works through server-rendered links and the active tab is marked with aria-current
- [x] #5 Tests cover the default Implementation tab, the Design and Spec placeholders, active-tab markup, and an unknown tab value
<!-- AC:END -->

## Implementation Plan

<!-- SECTION:PLAN:BEGIN -->
1. Add a tab catalog plus normalization and link helpers for implementation/design/spec, defaulting to implementation and accepting a ?tab= value. 2. For design and spec, build the sidebar nav from the summary read but skip the implementations query and return a placeholder body; keep the implementation flow and page states unchanged. 3. Render the tabs at the top of repository.ejs with the active tab marked aria-current, and conditionally render the tab body. 4. Add tab styles. 5. Test the default tab, active markup, the design/spec placeholders without an implementations query, and unknown-tab fallback, then run tests, lint, and build.
<!-- SECTION:PLAN:END -->

## Implementation Notes

<!-- SECTION:NOTES:BEGIN -->
The repository handler normalizes ?tab= to implementation/design/spec (default and unknown -> implementation), builds server-rendered tab links, and for design/spec skips the implementations query (only the summary read runs for the sidebar). The view renders the tabs with aria-current on the active one and an explicit empty placeholder for Design/Spec. Tests assert default+active markup, both placeholders with exactly one summary query, and unknown-tab fallback. Web suite: 56/56 with POSTGRES_DSN; lint and build pass.

Follow-up from review: tab order must be Design -> Spec -> Implementation; Implementation stays the default selection.

Tab display order is now Design -> Spec -> Implementation; Implementation remains the default selection. Test asserts the rendered nav order. Suite 56/56, lint and build clean.

Follow-up: add Merged and Released tabs after Implementation, both empty placeholders for now.

Added Merged and Released tabs after Implementation. Both are empty placeholders with their own lead and empty-state copy and skip the implementations query. Tests now cover all four non-implementation placeholders and the full Design -> Spec -> Implementation -> Merged -> Released order. Suite 58/58, lint and build clean.
<!-- SECTION:NOTES:END -->

## Final Summary

<!-- SECTION:FINAL_SUMMARY:BEGIN -->
Added server-rendered Implementation, Design, and Spec tabs to the per-repository page. Implementation is the default and keeps the existing lifecycle view and all its page states; Design and Spec render explicit empty placeholders and skip the implementations query. Tab links work without JavaScript and the active tab carries aria-current="page". Tests cover the default active tab, both placeholders (asserting only the summary query runs), and unknown-tab fallback; the full web suite, lint, and build pass.
<!-- SECTION:FINAL_SUMMARY:END -->
