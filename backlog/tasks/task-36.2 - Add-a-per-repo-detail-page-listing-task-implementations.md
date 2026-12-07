---
id: TASK-36.2
title: Add a per-repo detail page listing task implementations
status: Done
assignee:
  - '@jakobt'
created_date: '2026-12-07 10:48'
updated_date: '2026-12-07 10:52'
labels:
  - ui
  - frontend
dependencies:
  - TASK-36.1
references:
  - web/views/watched.ejs
  - web/views/partials/header.ejs
  - web/public/styles.css
  - web/src/watched/watched.controller.ts
  - spec/lifecycle.md
modified_files:
  - web/src/lifecycle/lifecycle-status.ts
  - web/src/repositories/repository.controller.ts
  - web/views/repository.ejs
  - web/src/app.module.ts
  - web/public/styles.css
  - web/src/lifecycle/lifecycle-status.spec.ts
  - web/src/repositories/repository.controller.spec.ts
  - web/README.md
parent_task_id: TASK-36
type: feature
ordinal: 50000
---

## Description

<!-- SECTION:DESCRIPTION:BEGIN -->
With lifecycle state readable in the web app (previous subtask), operators need a page per watched repository answering "what are the agents doing here, and what needs me?". This task adds the first page beyond the watched list: one repository's task implementations, where each stands in the life cycle, and links to the merge requests carrying the work.

The page is server-rendered like the watched page. Only projects present in the watched config are page-able — a repository the listener does not watch is a not-found state, never a page, so unwatched repositories are never surfaced. An empty repository (no implementations yet) and an unreachable database are explicit page states as well.
<!-- SECTION:DESCRIPTION:END -->

## Acceptance Criteria
<!-- AC:BEGIN -->
- [x] #1 A per-repository route lists the repository's task implementations, newest activity first
- [x] #2 Each implementation row shows task id, implement branch, a human-readable status label, a link to its merge request when one exists, hand-off round, relative last-update time, and failure reason when the status is terminal_failure
- [x] #3 The page carries a per-status summary of the repository's implementations
- [x] #4 A repository with no implementations yet renders an explicit empty state
- [x] #5 A project not in the watched config renders a not-found state; lifecycle rows of unwatched repositories are never surfaced
- [x] #6 A lifecycle status the UI does not specifically know renders as a neutral unknown pill, not an error or a crash
- [x] #7 The page renders its unavailable state when the database is unreachable
- [x] #8 Controller and view tests cover populated, empty, not-watched, and database-down cases
<!-- AC:END -->

## Implementation Plan

<!-- SECTION:PLAN:BEGIN -->
1. Add a RepositoryController for GET /repositories/:project, resolving the project against the watched config first: unknown projects are a 404 not-found state, so unwatched lifecycle rows are never surfaced.
2. Ask LifecycleStateService for the repository summary and its implementations concurrently; render empty, populated, database-unavailable, and watched-config-error page states without a server error.
3. Add lifecycle presentation helpers (status label/tone, per-status summary, relative time) and a repository view showing task id, branch, status pill, MR link, hand-off round, last update, and failure reason only for terminal_failure. Unknown statuses render as a neutral pill.
4. Style the summary pills, implementation list, and unavailable/empty/not-found states on the existing CSS tokens.
5. Test the controller/view with supertest for populated, empty, not-watched, unknown-status, and database-down cases.
<!-- SECTION:PLAN:END -->

## Implementation Notes

<!-- SECTION:NOTES:BEGIN -->
Added GET /repositories/:project backed by the watched config and lifecycle state. The page resolves membership before reading Postgres, renders a 404 not-found for unwatched projects without querying, and has explicit populated, empty, unknown-status, watched-config-error, and database-unavailable states. Presentation helpers provide status labels/tones, ordered per-status summaries, relative update times, and terminal-only failure reasons. Furrow styling extends the register/ruled-sheet language with status pills and an implementation register; Hallmark sloplint reports 0 FAIL.
<!-- SECTION:NOTES:END -->

## Final Summary

<!-- SECTION:FINAL_SUMMARY:BEGIN -->
Added the per-repository work-state page at /repositories/:project. The controller checks the watched config first, returns 404 for unwatched projects without touching Postgres, then renders the repository summary and implementations concurrently. Rows show task id, branch, human-readable status pill, merge-request link, hand-off round, relative update time, and a failure reason only for terminal_failure; unknown statuses are neutral. The page has explicit empty, not-found, config-error, and database-unavailable states. Verified with 40 passing web tests (populated order/fields, empty, not-watched with no lifecycle reads, unknown status, database-down, config error, escaping) and npm run build/lint.
<!-- SECTION:FINAL_SUMMARY:END -->
