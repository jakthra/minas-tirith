---
id: TASK-44
title: 'Show listener, worker, and database service status in the web UI'
status: Done
assignee:
  - '@jakobt'
created_date: '2026-12-23 14:48'
updated_date: '2026-12-23 14:52'
labels: []
dependencies: []
references:
  - web/src/watched/watched.controller.ts
  - web/src/repositories/repository.controller.ts
  - web/views/partials/header.ejs
  - src/internal/server/server.go
  - src/internal/worker/lifecycle/heartbeat.go
  - src/internal/worker/lifecycle/migrations/00003_service_heartbeats.sql
  - src/cmd/worker/main.go
modified_files:
  - src/internal/worker/lifecycle/migrations/00003_service_heartbeats.sql
  - src/internal/worker/lifecycle/heartbeat.go
  - src/internal/worker/lifecycle/heartbeat_test.go
  - src/cmd/worker/main.go
  - web/src/services/service-status.service.ts
  - web/src/app.module.ts
  - web/src/watched/watched.controller.ts
  - web/src/repositories/repository.controller.ts
  - web/views/partials/services.ejs
  - web/views/partials/header.ejs
  - web/views/watched.ejs
  - web/views/repository.ejs
  - web/public/styles.css
  - web/src/services/service-status.service.spec.ts
  - web/src/watched/watched.controller.spec.ts
  - web/src/repositories/repository.controller.spec.ts
  - web/README.md
  - src/README.md
type: feature
ordinal: 59000
---

## Description

<!-- SECTION:DESCRIPTION:BEGIN -->
The operator web UI lists watched repositories and their lifecycle work but never shows whether the services behind them are running. An operator cannot tell from the page whether the listener is accepting deliveries, the worker is executing workflows, or the lifecycle database is reachable, so a silent failure looks like ordinary idle work. Add a service status section to the web UI that reports the listener, worker, and database, using the listener health endpoint, a live database read, and a durable worker liveness signal; a probe failure must render a status state instead of failing the page.
<!-- SECTION:DESCRIPTION:END -->

## Acceptance Criteria
<!-- AC:BEGIN -->
- [x] #1 The web UI shows listener, worker, and database status with an up, down, or unknown state on the watched and repository pages
- [x] #2 Listener status comes from the listener health endpoint, and an unreachable or failing health check renders as down without failing the page
- [x] #3 Database status comes from a live read, and an unreachable database renders as down while the rest of the page still renders
- [x] #4 Worker status comes from a recent worker liveness signal, with a stale or missing signal rendered as down or unknown with a readable detail
- [x] #5 Service probes are isolated and bounded so no page handler fails with a server error because a probe failed or timed out
- [x] #6 Automated tests cover listener up and down, database up and down, fresh, stale, and missing worker heartbeats, probe timeouts, and the rendered service section
- [x] #7 The service status behavior is documented in the web UI README
<!-- AC:END -->

## Implementation Plan

<!-- SECTION:PLAN:BEGIN -->
1. Add a `service_heartbeats` Goose migration and a worker heartbeat writer that records liveness immediately and on an interval once the Temporal workers are started.
2. Add a web `ServiceStatusService` that probes the listener health endpoint, the lifecycle database, and the worker heartbeat with bounded, isolated checks and returns up/down/unknown states.
3. Render a Services section in the shared sidebar on the watched and repository pages, passing the status snapshot from both controllers and styling the states.
4. Add Go heartbeat tests and web service/controller tests for up, down, unknown, timeout, and stale or missing heartbeat cases.
5. Document the service status behavior in the web UI README.
<!-- SECTION:PLAN:END -->

## Implementation Notes

<!-- SECTION:NOTES:BEGIN -->
Added `00003_service_heartbeats.sql` (one liveness row per service) and `lifecycle.StartHeartbeat`, started in `cmd/worker` after the Temporal workers and stopped before the pool closes. The worker refreshes its row every 10 seconds; a failed write is logged and retried rather than crashing the worker.

Added the web `ServiceStatusService`: it probes the listener `GET /healthz` (2-second bound), runs a live `SELECT 1`, and reads the worker heartbeat from `service_heartbeats`. The database read decides whether the worker can be judged at all; a heartbeat older than 30 seconds or absent shows down, and an unreadable heartbeat shows unknown. Probes run in parallel and every failure is returned as a state, never thrown.

Rendered a Services block in the shared sidebar (new `partials/services.ejs` plus CSS) so it appears on the watched and repository pages; both controllers pass the snapshot into their page models.

Verification: `go test ./...` (src), `npm test`, `npm run build`, and `npm run lint` (web) pass. Go tests cover immediate and repeated heartbeat writes and stopping the writer; web tests cover all-up, listener non-success/timeout/invalid URL, database down, and fresh/stale/missing/unreadable worker heartbeats, plus the rendered Services section on both pages.
<!-- SECTION:NOTES:END -->

## Final Summary

<!-- SECTION:FINAL_SUMMARY:BEGIN -->
Added a Services block to the web UI sidebar, visible on the watched and repository pages, reporting the listener, worker, and database. Listener state comes from its bounded /healthz probe, database state from a live SELECT 1, and worker state from a new service_heartbeats row the worker refreshes every 10 seconds; stale or missing heartbeats show down, and an unreadable heartbeat shows unknown. Every probe failure renders as a state and never fails the page. Added the Goose migration, worker heartbeat writer, controller wiring, styles, and documentation. Verified with `go test ./...`, `npm test`, `npm run build`, and `npm run lint`. No live-stack migration was run because no Docker daemon is available in this environment; the migration is additive and applied by the worker at startup.
<!-- SECTION:FINAL_SUMMARY:END -->
