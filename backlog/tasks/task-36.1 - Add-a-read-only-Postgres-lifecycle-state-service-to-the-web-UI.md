---
id: TASK-36.1
title: Add a read-only Postgres lifecycle state service to the web UI
status: Done
assignee:
  - '@jakobt'
created_date: '2026-12-07 10:48'
updated_date: '2026-12-07 10:50'
labels:
  - ui
  - nestjs
dependencies: []
references:
  - src/internal/worker/lifecycle/migrations
  - src/internal/worker/lifecycle/state.go
  - web/src/watched/watched-config.service.ts
  - web/src/config.ts
  - justfile
modified_files:
  - web/src/config.ts
  - web/src/lifecycle/lifecycle-status.ts
  - web/src/lifecycle/lifecycle-pool.ts
  - web/src/lifecycle/lifecycle-state.service.ts
  - web/src/app.module.ts
  - web/src/lifecycle/lifecycle-state.service.spec.ts
  - web/src/lifecycle/lifecycle-status.spec.ts
  - web/package.json
  - web/package-lock.json
  - justfile
  - web/README.md
parent_task_id: TASK-36
type: feature
ordinal: 49000
---

## Description

<!-- SECTION:DESCRIPTION:BEGIN -->
The web app can currently read only the watched-repositories YAML. The work state it needs to show lives in the implementations table defined by the lifecycle Goose migrations (src/internal/worker/lifecycle/migrations) and written exclusively by the agents' activities. This task gives the web app a read-only data path to that state, without making the web app a writer and without putting state logic in templates.

Decided in discussion: the web app connects to Postgres directly (a new pg dependency and a DSN setting, mirroring how WATCHED_CONFIG already points the web app at a Go-owned file), and selects explicit display-safe columns only — the same boundary discipline the watched config service applies to secrets. Two reads are needed: per-repository aggregates (count per status, last activity) for navigation badges and the watched list, and one repository's implementation rows for its detail page.

The web app must never write and never migrate. A database outage is a page state ("work state unavailable"), never a crash.
<!-- SECTION:DESCRIPTION:END -->

## Acceptance Criteria
<!-- AC:BEGIN -->
- [x] #1 A service in web/src reads lifecycle state from Postgres using SELECT queries only; the web app never writes and never runs migrations
- [x] #2 Per-repository aggregates are readable: a count per lifecycle status and the most recent updated_at per repository
- [x] #3 One repository's implementations are readable with at least task id, implement branch, status, merge-request number and URL when present, hand-off round, last update, and failure reason when terminal
- [x] #4 Lifecycle repositories are matched to watched projects correctly, accounting for watched project being the route segment (e.g. BeanieGenie) while rows store the full name (e.g. root/BeanieGenie)
- [x] #5 Connection settings resolve from an environment variable with a dev default matching the dev stack, documented where run-web is documented
- [x] #6 When Postgres is unreachable, reads surface an explicit unavailable state that callers can render without; never an exception that reaches the request handler as a 500
- [x] #7 Unit tests cover the aggregate read, the per-repository read, and the unreachable-database path
<!-- AC:END -->

## Implementation Plan

<!-- SECTION:PLAN:BEGIN -->
1. Add POSTGRES_DSN resolution (env override, dev default matching the compose stack) to web/src/config.ts and document it in the justfile run-web recipe and web/README.md.
2. Add the pg dependency and a lifecycle module: an injectable read-only queryable (Pool) plus LifecycleStateService.
3. Implement summaries(projects) grouped by repository/status (counts + max updated_at) and implementations(project) with explicit display-safe columns, matching the watched route segment to the repository's last path segment.
4. Map every read failure (connection refused, timeout, query error) to an explicit { status: 'unavailable' } result; never throw to the controller.
5. Unit-test summaries, implementations, status mapping, and the unreachable-database path with a fake queryable.
<!-- SECTION:PLAN:END -->

## Implementation Notes

<!-- SECTION:NOTES:BEGIN -->
Implemented the read-only lifecycle data path: POSTGRES_DSN resolution (dev default matching compose), a parameterized pg pool with short timeouts, LifecycleStateService.summaries/implementations selecting explicit display-safe columns, repository matching by last path segment, and a generic unavailable result on any database error. Added unit tests for aggregation, per-repository reads, full-name matching, unknown statuses, and the unreachable path; documented POSTGRES_DSN for run-web.
<!-- SECTION:NOTES:END -->

## Final Summary

<!-- SECTION:FINAL_SUMMARY:BEGIN -->
Added a read-only lifecycle data path to the web app. web/src/config.ts resolves POSTGRES_DSN with the compose-stack dev default; a pg pool with short connection/query timeouts is injected as LIFECYCLE_POOL; LifecycleStateService exposes summaries(projects) (count per status and max updated_at) and implementations(project) (task id, branch, status, MR number/URL, hand-off round, update time, failure reason). Repository names are matched to watched projects by their last path segment, so root/BeanieGenie maps to BeanieGenie. Every database error becomes an explicit { status: 'unavailable' } result with a generic message, so no read reaches a handler as a 500. Verified with vitest (24 tests passing, including aggregation, per-repository reads, full-name matching, unknown statuses, and unreachable database) and npm run build. POSTGRES_DSN is documented in the justfile run-web recipe and web/README.md.
<!-- SECTION:FINAL_SUMMARY:END -->
