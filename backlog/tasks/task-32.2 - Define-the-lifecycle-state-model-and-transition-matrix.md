---
id: TASK-32.2
title: Define the lifecycle state model and transition matrix
status: Done
assignee:
  - '@opencode'
created_date: '2026-12-06 15:56'
updated_date: '2026-12-06 16:21'
labels:
  - lifecycle
  - model
milestone: m-0
dependencies: []
references:
  - src/internal/worker/lifecycle
modified_files:
  - src/internal/worker/lifecycle/machine.go
  - src/internal/worker/lifecycle/state.go
  - src/internal/worker/lifecycle/transition.go
  - src/internal/worker/lifecycle/state_test.go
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
- [x] #1 A versioned `lifecycle.State` (v1) models the statuses `implementation_started`, `awaiting_refiner`, `refiner_answer_recorded`, `implementation_resumed`, `ready_for_review`, and `terminal_failure`
- [x] #2 The state carries repository and MR/branch identifiers, task id and path, starting task commit, base branch, implement branch, work commits, latest refiner answer commit and comment id, hand-off comment id and round, last update, and state version
- [x] #3 Validation rejects unknown versions, missing required fields, and internally inconsistent states with clear errors
- [x] #4 A transition matrix encodes every legal transition and refuses every illegal transition without coercion
- [x] #5 Transition application is idempotent by content, so replaying the same transition and payload is a no-op
- [x] #6 The implementation key is provider + repository + implement branch, and exists before an MR does
- [x] #7 Table-driven unit tests cover round-trip, every legal and illegal transition, idempotent replay, and malformed or unknown-version payloads
<!-- AC:END -->

## Implementation Plan

<!-- SECTION:PLAN:BEGIN -->
1. Add src/internal/worker/lifecycle/state.go: Key, Status constants (v1), State struct with all AC#2 fields, NewState constructor, and Validate (version, required fields per status, cross-field consistency). 2. Add transition.go: the legal transition matrix, typed Transition payload, content-based idempotent Apply, and clear ErrIllegalTransition/ErrUnknownVersion/ErrInvalidState errors; hand-off rounds increment on entering awaiting_refiner. 3. Add table-driven tests: round-trip through JSON, every legal and illegal transition, idempotent replay, malformed/unknown-version/missing-field/inconsistent states. 4. gofmt, go vet, go test ./internal/worker/lifecycle, then finalize the task and commit.
<!-- SECTION:PLAN:END -->

## Implementation Notes

<!-- SECTION:NOTES:BEGIN -->
Added the pure lifecycle model package src/internal/worker/lifecycle: state.go (StateVersion=1, six Status constants, Key=provider+repository+implement branch, State with all AC#2 fields, NewState, Validate with version/missing-field/per-status/cross-field checks, sentinel errors) and transition.go (7-entry transition matrix, LegalTransition/LegalTransitions, Transition payload, content-idempotent State.Apply that increments the hand-off round on awaiting_refiner and appends/dedupes work commits). Tests are table-driven: JSON round trip for all six statuses, every legal and every illegal transition pair, idempotent replay, same-status-conflicting-payload refusal, new hand-off round history, missing/corrupt/inconsistent validation, and constructor field rejection. go vet and go test ./internal/worker/lifecycle -count=1 pass; full go test ./... -count=1 passes.

Refactor after review: separated the payload-free state graph from the business transitions. New package src/internal/statemachine provides a generic Machine[S] (states, edges, Allows/Targets/Terminal, construction validation) that knows nothing about transition causes or payloads. lifecycle/machine.go now owns only the status graph and terminality, and lifecycle/transition.go owns the business Transition payload and Apply, asking the machine for legality. Status.Valid and Status.Terminal delegate to the machine, removing the hardcoded second source of truth. New statemachine unit tests cover graph validation, Allows/Targets/Terminal, unknown states, and copy semantics; all lifecycle tests still pass. go vet and full go test ./... pass.

Simplification after review: deleted the generic src/internal/statemachine package and folded the graph into lifecycle/machine.go as one declarative map[Status][]Status plus validStatus/canMove/terminalStatus. Removed the duplicated validateTransition payload checks; State.Validate already enforces every required field and inconsistency, so Apply now only checks graph legality, applies payload, and validates the result. Replaced hand-written commit membership with slices.Contains/Clone. No new dependency. go vet and full go test ./... pass.
<!-- SECTION:NOTES:END -->

## Final Summary

<!-- SECTION:FINAL_SUMMARY:BEGIN -->
Defined the provider-independent life-cycle model in src/internal/worker/lifecycle. state.go adds the v1 State with every AC#2 field, the provider+repository+implement-branch Key that exists before an MR, a constructor for implementation_started, and Validate that rejects unknown versions, missing required fields, and inconsistent states with wrapped sentinel errors. transition.go adds the seven legal transitions (implementation_started to ready_for_review/awaiting_refiner, awaiting_refiner to refiner_answer_recorded, refiner_answer_recorded to implementation_resumed, implementation_resumed to ready_for_review/awaiting_refiner/terminal_failure), refuses every other move, and applies transitions idempotently by content so activity retries are no-ops; entering awaiting_refiner increments the hand-off round and work commits append/dedupe. Verification: go vet plus table-driven tests (round trip, all legal/illegal pairs, replay, malformed states) pass, and the full go test ./... suite passes. No store, activities, or writers are included; those are later subtasks.
<!-- SECTION:FINAL_SUMMARY:END -->
