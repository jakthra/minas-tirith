---
id: TASK-39
title: Show task implementation progress and current state in the web UI
status: Done
assignee:
  - '@opencode'
created_date: '2026-12-07 11:07'
updated_date: '2026-12-07 11:19'
labels:
  - ui
  - frontend
dependencies:
  - TASK-37
references:
  - spec/lifecycle.md
  - web/src/lifecycle/lifecycle-status.ts
  - web/views/repository.ejs
  - web/public/styles.css
modified_files:
  - web/src/lifecycle/lifecycle-status.ts
  - web/src/lifecycle/lifecycle-status.spec.ts
  - web/src/repositories/repository.controller.spec.ts
  - web/views/repository.ejs
  - web/public/styles.css
type: feature
ordinal: 54000
---

## Description

<!-- SECTION:DESCRIPTION:BEGIN -->
Operators can see that a task implementation exists and its raw lifecycle status (TASK-36), but not how far that implementation has progressed or what happens next. A status pill such as implementation_started, awaiting_refiner, or implementation_resumed does not tell a reader where the task sits in the cycle without consulting spec/lifecycle.md. The per-repo page shows branch, merge request, hand-off round, and last update, yet nothing conveys stage, remaining refiner rounds, or who the cycle is waiting on.

This task adds a progress and current-state presentation to the existing server-rendered operator UI, derived from the lifecycle rows the worker already writes. Progress must come from the state machine and the row fields (status, handoff_round, updated_at), never from guessing percentages, parsing branch names, or reading merge-request prose. Unknown statuses from a newer worker must degrade to an explicit unknown presentation rather than break the page. The blank-row bug in TASK-37 is a prerequisite so the result can be verified against real rows.
<!-- SECTION:DESCRIPTION:END -->

## Acceptance Criteria
<!-- AC:BEGIN -->
- [x] #1 Every implementation listed on /repositories/:project shows its current state and a progress position through the implementation cycle, with completed, current, and upcoming stages visually distinct
- [x] #2 Progress and state are derived only from lifecycle row data (status, handoff_round, updated_at) and the state model in spec/lifecycle.md; the web app adds no writes, tables, or columns and does not parse branch names or merge-request prose
- [x] #3 Refiner hand-off work shows the round against the 3-round bound; awaiting_user states what human decision is pending; terminal_failure shows its failure reason
- [x] #4 A status the web app does not know renders as an explicit unknown state without breaking the page or the progress display
- [x] #5 The same state mapping is used wherever lifecycle state appears in the UI, including per-repository aggregates, so labels, tones, and ordering do not disagree between views
- [x] #6 Tests cover every known status plus an unknown status, the hand-off bound, and page rendering for populated, empty, and database-unavailable cases
<!-- AC:END -->

## Implementation Plan

<!-- SECTION:PLAN:BEGIN -->
1. Replace the scattered status sets/order with one status catalog so labels, tones, and aggregate ordering share a single source. 2. Add a cycle-progress model derived from status and handoff_round: ordered stages with complete/current/upcoming, the 3-round hand-off bound, the awaiting_user pending decision, terminal_failure, and an explicit unknown state. 3. Render the progress stepper in the per-repository view with matching styles. 4. Add unit tests for every status plus unknown and the hand-off bound, and controller tests for populated, empty, unknown, and database-unavailable pages.
<!-- SECTION:PLAN:END -->

## Implementation Notes

<!-- SECTION:NOTES:BEGIN -->
Added a single status catalog (label/tone/order/stage) that aggregates and per-implementation progress both derive from. cycleProgress() maps status + handoff_round to complete/current/upcoming stages with the 3-round bound, the awaiting_user pending decision, terminal_failure, and an explicit unknown state. The repository page renders the stepper and hand-off line; tests cover every status, unknown, the bound, and populated/empty/unavailable rendering.

Verification: unit tests cover all seven known statuses plus an unknown status and every progress branch; controller tests cover a populated page (complete/current/upcoming, aria-current, failure), awaiting_user with the spent bound, an unknown status, the empty state, and the database-unavailable state. Web suite passed 52/52 with POSTGRES_DSN; lint and build pass.
<!-- SECTION:NOTES:END -->

## Final Summary

<!-- SECTION:FINAL_SUMMARY:BEGIN -->
Added cycle progress and current-state presentation to the per-repository page. A single status catalog now drives labels, tones, aggregate ordering, and progress, so the sidebar, watched list, and repository page cannot disagree. Progress is derived only from status and handoff_round: an ordered Implementation / Refiner hand-off / Ready-for-review stepper with complete, current, and upcoming stages; the round against the 3-round bound; an explicit pending human decision for awaiting_user; a failed state for terminal_failure; and an explicit unknown state for statuses a newer worker may add. No writes, tables, or columns were added and nothing parses branch names or MR prose. Verified with unit and rendered-page tests, lint, build, and the real dev database.
<!-- SECTION:FINAL_SUMMARY:END -->
