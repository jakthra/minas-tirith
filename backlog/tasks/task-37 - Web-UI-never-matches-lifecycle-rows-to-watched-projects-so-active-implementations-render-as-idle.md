---
id: TASK-37
title: >-
  Web UI never matches lifecycle rows to watched projects, so active
  implementations render as idle
status: Done
assignee:
  - '@opencode'
created_date: '2026-12-07 11:03'
updated_date: '2026-12-07 11:19'
labels:
  - ui
  - frontend
dependencies: []
references:
  - web/src/lifecycle/lifecycle-state.service.ts
  - web/src/repositories/repository.controller.ts
  - web/src/lifecycle/lifecycle-state.service.spec.ts
  - spec/lifecycle.md
modified_files:
  - web/src/lifecycle/lifecycle-state.service.ts
  - web/src/lifecycle/lifecycle-state.service.spec.ts
  - web/src/lifecycle/lifecycle-state.postgres.spec.ts
type: bug
ordinal: 52000
---

## Description

<!-- SECTION:DESCRIPTION:BEGIN -->
The operator UI's work-state pages always look empty while agents are working. Both lifecycle queries compare the repository's last path segment against a parameter that `pg` sends as a Postgres array, so the comparison can never be true and the queries return zero rows even when `implementations` has current rows.

Reproduction reported by the user: start the dev stack and run `just commit-sample-story`. The repository page still shows "No task implementations yet" and the sidebar badge stays `idle` instead of reflecting implementation state.

Observed against the running dev database: `implementations` contains six `root/BeanieGenie` rows (five `ready_for_review`, one `awaiting_user`), yet `/` and `/repositories/BeanieGenie` render "No work yet" / "No task implementations yet". Running the service's query directly shows the cause: with `$1` bound to `["BeanieGenie","Odin"]` (or `["BeanieGenie"]`) Postgres infers `text` and compares against the literal array string, returning no rows; binding the same value as a scalar returns the expected rows.

The watched config declares `project: BeanieGenie`, while lifecycle rows store the provider name `root/BeanieGenie`; the intended match is the last path segment. The failure is silent: it looks like no agent work exists rather than a database error, so operators miss active and attention-needing work.
<!-- SECTION:DESCRIPTION:END -->

## Acceptance Criteria
<!-- AC:BEGIN -->
- [x] #1 The repository summary query returns counts for watched projects when lifecycle rows exist (repository `root/BeanieGenie` matches watched project `BeanieGenie`)
- [x] #2 The per-repository implementation query returns that project's rows, newest first, when lifecycle rows exist
- [x] #3 Projects without lifecycle rows still render the explicit zero-work state, and rows for unwatched projects are never surfaced
- [x] #4 Tests cover the real SQL parameter binding (not only stubbed query results) so a repository with rows cannot regress to an empty/idle page
<!-- AC:END -->

## Implementation Plan

<!-- SECTION:PLAN:BEGIN -->
1. Bind the watched-project list to the summary query with a real Postgres array (ANY($1)) so the last-path-segment match works. 2. Keep the per-repository query scalar and verify its newest-first ordering. 3. Add a Postgres integration test that creates a scratch database, applies the implementations schema, seeds watched and unwatched rows, and asserts summary counts, per-repo rows, empty projects, and unwatched exclusion. 4. Run the web test suite with POSTGRES_DSN plus lint/build.
<!-- SECTION:PLAN:END -->

## Implementation Notes

<!-- SECTION:NOTES:BEGIN -->
Summary query now binds the watched-project array with = ANY($1); the previous = $1 compared text against the array literal and matched nothing. Added a real-Postgres integration spec that seeds a scratch database (skipped when POSTGRES_DSN is unset) to cover binding, last-path-segment matching, newest-first ordering, empty projects, and unwatched-row exclusion.

Verification: web suite with POSTGRES_DSN passed 52/52 including the real-Postgres spec; without POSTGRES_DSN 40 pass and the 3 integration tests skip. npm run lint and npm run build pass. Running the built service against the dev database now returns BeanieGenie total 6 (5 ready_for_review, 1 awaiting_user) and six implementations newest first.
<!-- SECTION:NOTES:END -->

## Final Summary

<!-- SECTION:FINAL_SUMMARY:BEGIN -->
Fixed the empty/idle work-state pages. The summary query bound the watched-project array to '= $1', which Postgres compared as text against the array literal and never matched; it now uses '= ANY($1)'. The per-repository query already bound a scalar and returns rows newest first. Added a real-Postgres integration spec that creates a scratch database, seeds watched and unwatched rows, and proves the binding, last-path-segment match, ordering, empty project, and unwatched exclusion (skipped without POSTGRES_DSN, matching the worker's integration tests). Verified with the suite, lint, build, and the running service against the dev database.
<!-- SECTION:FINAL_SUMMARY:END -->
