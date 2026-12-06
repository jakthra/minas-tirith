---
id: TASK-32.4
title: Add lifecycle activities and wire them into the worker
status: Done
assignee:
  - '@jakob'
created_date: '2026-12-06 15:56'
updated_date: '2026-12-06 19:45'
labels:
  - lifecycle
  - temporal
milestone: m-0
dependencies:
  - TASK-32.3
references:
  - src/cmd/worker/main.go
  - src/internal/worker/taskimplementation/template.go
  - src/internal/worker/userstoryreview/template.go
parent_task_id: TASK-32
type: feature
ordinal: 40000
---

## Description

<!-- SECTION:DESCRIPTION:BEGIN -->
The store must only be reached from Temporal activities so workflow bodies stay deterministic, and both agent templates must reach it on their own task queues. This subtask adds the shared activity set and the single worker-level pool wiring that the agent writer subtasks depend on.
<!-- SECTION:DESCRIPTION:END -->

## Acceptance Criteria
<!-- AC:BEGIN -->
- [x] #1 A shared `lifecycle.Activities` set exposes record and read activities backed by the lifecycle store
- [x] #2 Both `taskimplementation/template.go` and `userstoryreview/template.go` register the lifecycle activities on their task queues
- [x] #3 `cmd/worker/main.go` creates one `pgxpool`, applies migrations at startup, and injects it into both templates, matching the existing Temporal client wiring shape
- [x] #4 Workflow code never accesses the database directly; all lifecycle reads and writes go through activities
- [x] #5 Tests verify the activities are registered and wired on both queues
<!-- AC:END -->

## Implementation Plan

<!-- SECTION:PLAN:BEGIN -->
1. Add 'lifecycle.Activities' in src/internal/worker/lifecycle/activities.go exposing three Temporal activities backed by the store: start (store.Create for implementation_started), recordTransition (store.RecordTransition), and read (store.Read). Nil store fails with a clear error. Activity type names are constants (lifecycle.start, lifecycle.recordTransition, lifecycle.read).
2. Make shared activity names first-class in the worker Starter: both agent templates must register the lifecycle set, but Starter currently rejects a duplicate activity name globally. Track the queues each activity name is registered on, allow a shared name across templates, and make ExecuteActivity/activityOptions refuse an ambiguous name with a clear error so external activity invocation can never silently pick the wrong queue. Update starter tests.
3. Inject the store into both templates: taskimplementation.Template and userstoryreview.Template take a *lifecycle.Store, build a lifecycle.Activities, and list its three activities. Update the listener (nil store, registration only) and test call sites.
4. Wire cmd/worker/main.go: require cfg.Postgres.DSN, open one pgxpool, apply lifecycle.Migrate at startup, build one lifecycle.Store, and pass it into both templates; close the pool on shutdown.
5. Tests: lifecycle activity unit tests (nil store, names), both template registration tests assert the lifecycle activities and that the starter accepts both templates sharing them, and a worker-level starter test proves a shared name resolves on both queues while ambiguous external invocation is rejected. Run go build ./... and the package tests.
<!-- SECTION:PLAN:END -->

## Implementation Notes

<!-- SECTION:NOTES:BEGIN -->
Implemented the shared lifecycle activity set in src/internal/worker/lifecycle/activities.go: Start (store.Create for implementation_started), RecordTransition, and Read, with stable type names lifecycle.start, lifecycle.recordTransition, lifecycle.read. A nil store (listener registration) fails clearly per activity.

Both templates now take a *lifecycle.Store, build lifecycle.NewActivities, and register the three activities on their own task queues. cmd/worker/main.go requires POSTGRES_DSN, opens one pgxpool, applies lifecycle.Migrate at startup, and injects one Store into both templates; the pool closes after the workers drain. The listener registers with nil clients/store.

One prerequisite surfaced: Starter rejected a duplicate activity name globally, which a shared activity set necessarily produces. activityQueues now maps a name to every queue that registers it; shared names are accepted, and standalone ExecuteActivity/activityOptions refuses an ambiguous name instead of silently picking a queue. Added ActivityQueues accessor for wiring tests.

Verification: go build ./... and go test ./... pass. New/updated tests: lifecycle activity names and nil-store errors; both template registrations list the lifecycle activities; TestStarterSharedActivityRunsOnEveryQueue; TestLifecycleActivitiesWiredOnBothQueues proves all three lifecycle activities resolve to both base-userstoryreview and base-taskimplementation while the classification stays unique to one queue.
<!-- SECTION:NOTES:END -->

## Final Summary

<!-- SECTION:FINAL_SUMMARY:BEGIN -->
Added the shared lifecycle Temporal activity set and worker wiring. src/internal/worker/lifecycle/activities.go exposes Start (create implementation_started), RecordTransition, and Read, all backed by the Postgres store and named lifecycle.start, lifecycle.recordTransition, lifecycle.read. Both agent templates accept a *lifecycle.Store and register the set on their own task queues; cmd/worker/main.go opens one pgxpool, runs the embedded Goose migrations at startup, and injects a single store into both templates. The worker now requires POSTGRES_DSN and fails fast without it.

Shared activity names required a small worker-core correction: Starter previously rejected any duplicate activity name, which both templates sharing the lifecycle set necessarily triggers. activityQueues now records every queue for a name, shared registration is accepted, and standalone ExecuteActivity refuses ambiguous names instead of choosing one implicitly.

Verification: go build ./... and go test ./... pass. Tests cover the lifecycle activity names and nil-store errors, both template registrations, shared-name Starter behavior, and a worker-level test proving the three lifecycle activities resolve on both task queues while the backlog classification remains unique.
<!-- SECTION:FINAL_SUMMARY:END -->
