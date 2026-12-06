---
id: TASK-32.8
title: Document the lifecycle state model and Goose migrations
status: To Do
assignee: []
created_date: '2026-12-06 15:56'
updated_date: '2026-12-06 15:56'
labels:
  - documentation
  - lifecycle
milestone: m-0
dependencies:
  - TASK-32.5
  - TASK-32.6
  - TASK-32.7
references:
  - src/README.md
  - src/internal/worker/lifecycle
parent_task_id: TASK-32
type: docs
ordinal: 44000
---

## Description

<!-- SECTION:DESCRIPTION:BEGIN -->
Operators, future agents, and the TASK-31 and TASK-33 consumers need one place that explains the state model, why Postgres with Goose is the source of truth, who writes which transition, and how to add and apply migrations. Without it the design survives only in this task record and the code.
<!-- SECTION:DESCRIPTION:END -->

## Acceptance Criteria
<!-- AC:BEGIN -->
- [ ] #1 src/README.md documents the versioned state model, the statuses, and the lifecycle transitions
- [ ] #2 The documentation states the source of truth and its rationale, including the rejected alternatives
- [ ] #3 The documentation describes the Goose migration set, how to add a migration, and how to apply or inspect it
- [ ] #4 The documentation covers the Store API, the writer table, concurrency and idempotency semantics, and the fallback/adoption policy
- [ ] #5 The documentation explains how TASK-31 and a parent orchestrator consume the state
<!-- AC:END -->
