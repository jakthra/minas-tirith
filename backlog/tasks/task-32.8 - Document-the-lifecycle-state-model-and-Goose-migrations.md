---
id: TASK-32.8
title: Document the lifecycle state model and Goose migrations
status: Done
assignee:
  - '@opencode'
created_date: '2026-12-06 15:56'
updated_date: '2026-12-06 20:12'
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
modified_files:
  - src/README.md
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
- [x] #1 src/README.md documents the versioned state model, the statuses, and the lifecycle transitions
- [x] #2 The documentation states the source of truth and its rationale, including the rejected alternatives
- [x] #3 The documentation describes the Goose migration set, how to add a migration, and how to apply or inspect it
- [x] #4 The documentation covers the Store API, the writer table, concurrency and idempotency semantics, and the fallback/adoption policy
- [x] #5 The documentation explains how TASK-31 and a parent orchestrator consume the state
<!-- AC:END -->

## Implementation Plan

<!-- SECTION:PLAN:BEGIN -->
1. Read the lifecycle package (state.go, machine.go, transition.go, store.go, migrate.go, adoption.go, activities.go) and the two writers to state the model from the code, not the task prose.
2. Add a '## Lifecycle state' section to src/README.md covering: versioned State + statuses + transition matrix; source of truth (Postgres) and rejected alternatives; Goose migration set, adding a migration, applying/inspecting it (just recipe); Store API; writer table; concurrency and idempotency; fallback/adoption; TASK-31 and parent-orchestrator consumption.
3. Update the Architecture tree to show internal/worker/lifecycle.
4. Proof: headings/structure check and gofmt-free markdown review; record changed files on the task.
<!-- SECTION:PLAN:END -->

## Implementation Notes

<!-- SECTION:NOTES:BEGIN -->
Documented in src/README.md as '## Lifecycle state' (plus an internal/worker/lifecycle entry in the Architecture tree). The section covers the v1 State and statuses, the transition matrix with its writer table, the Postgres source of truth and rejected alternatives, the embedded Goose set, how to add/apply/inspect migrations (just postgres-migrate), the Store API and activity names, writers and update points, compare-and-swap concurrency and content idempotency, adoption, and how TASK-31 and a parent orchestrator consume the state. Content was written from the package code (state.go, machine.go, transition.go, store.go, migrate.go, adoption.go, activities.go) and both writers, not only from the task prose.
<!-- SECTION:NOTES:END -->

## Final Summary

<!-- SECTION:FINAL_SUMMARY:BEGIN -->
Added the lifecycle state documentation to src/README.md: the versioned state model and statuses, the transition matrix and writer table, the Postgres source of truth and rejected alternatives, the embedded Goose migration workflow, the Store API and Temporal activity surface, concurrency/idempotency and adoption semantics, and how TASK-31 and a parent orchestrator consume the state. Also added internal/worker/lifecycle to the Architecture tree. No code changed; the section states the behavior implemented by TASK-32.1-32.7.
<!-- SECTION:FINAL_SUMMARY:END -->
