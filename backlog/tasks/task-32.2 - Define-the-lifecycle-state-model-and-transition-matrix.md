---
id: TASK-32.2
title: Define the lifecycle state model and transition matrix
status: To Do
assignee: []
created_date: '2026-12-06 15:56'
labels:
  - lifecycle
  - model
milestone: m-0
dependencies: []
references:
  - src/internal/worker/lifecycle
parent_task_id: TASK-32
type: feature
ordinal: 38000
---

## Description

<!-- SECTION:DESCRIPTION:BEGIN -->
TASK-32 needs one versioned state model that the implementation agent, the refiner agent, and future consumers (TASK-31, TASK-33) all share. Without a pure, validated model the store and activities would each encode statuses and legal transitions differently, and illegal or replayed transitions could silently corrupt the cycle. This subtask builds the provider-independent model in `src/internal/worker/lifecycle` before any storage exists.
<!-- SECTION:DESCRIPTION:END -->

## Acceptance Criteria
<!-- AC:BEGIN -->
- [ ] #1 A versioned `lifecycle.State` (v1) models the statuses `implementation_started`, `awaiting_refiner`, `refiner_answer_recorded`, `implementation_resumed`, `ready_for_review`, and `terminal_failure`
- [ ] #2 The state carries repository and MR/branch identifiers, task id and path, starting task commit, base branch, implement branch, work commits, latest refiner answer commit and comment id, hand-off comment id and round, last update, and state version
- [ ] #3 Validation rejects unknown versions, missing required fields, and internally inconsistent states with clear errors
- [ ] #4 A transition matrix encodes every legal transition and refuses every illegal transition without coercion
- [ ] #5 Transition application is idempotent by content, so replaying the same transition and payload is a no-op
- [ ] #6 The implementation key is provider + repository + implement branch, and exists before an MR does
- [ ] #7 Table-driven unit tests cover round-trip, every legal and illegal transition, idempotent replay, and malformed or unknown-version payloads
<!-- AC:END -->
