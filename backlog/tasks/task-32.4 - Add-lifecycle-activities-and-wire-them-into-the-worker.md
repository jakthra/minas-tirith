---
id: TASK-32.4
title: Add lifecycle activities and wire them into the worker
status: To Do
assignee: []
created_date: '2026-12-06 15:56'
updated_date: '2026-12-06 15:56'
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
- [ ] #1 A shared `lifecycle.Activities` set exposes record and read activities backed by the lifecycle store
- [ ] #2 Both `taskimplementation/template.go` and `userstoryreview/template.go` register the lifecycle activities on their task queues
- [ ] #3 `cmd/worker/main.go` creates one `pgxpool`, applies migrations at startup, and injects it into both templates, matching the existing Temporal client wiring shape
- [ ] #4 Workflow code never accesses the database directly; all lifecycle reads and writes go through activities
- [ ] #5 Tests verify the activities are registered and wired on both queues
<!-- AC:END -->
