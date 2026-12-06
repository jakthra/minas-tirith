---
id: TASK-32.5
title: Record lifecycle state from the implementation agent
status: Done
assignee:
  - '@opencode'
created_date: '2026-12-06 15:56'
updated_date: '2026-12-06 19:48'
labels:
  - lifecycle
  - taskimplementation
milestone: m-0
dependencies:
  - TASK-32.4
references:
  - src/internal/worker/taskimplementation/workflow.go
modified_files:
  - src/internal/worker/taskimplementation/lifecycle.go
  - src/internal/worker/taskimplementation/workflow.go
  - src/internal/worker/taskimplementation/lifecycle_test.go
  - src/internal/worker/taskimplementation/taskimplementation_test.go
parent_task_id: TASK-32
type: feature
ordinal: 41000
---

## Description

<!-- SECTION:DESCRIPTION:BEGIN -->
The implementation workflow is the first writer of lifecycle state. It must record that an implementation started at branch creation and record its outcome after MR submission, so a restart or the TASK-31 resume route can find the task commit, work commit, MR, and whether the refiner is awaited, without parsing branch names or MR text.
<!-- SECTION:DESCRIPTION:END -->

## Acceptance Criteria
<!-- AC:BEGIN -->
- [x] #1 The workflow records `implementation_started` after `CreateImplementationBranch`, keyed by provider + repository + implement branch, with MR fields empty
- [x] #2 After `SubmitMergeRequest` the workflow records `ready_for_review` for a complete outcome, or `awaiting_refiner` for a partial draft outcome with MR number, hand-off comment id, and work commit
- [x] #3 A successful transition is observable through the lifecycle read activity after the implementation run
- [x] #4 Temporal test-environment tests assert the started write and both outcome branches
<!-- AC:END -->

## Implementation Plan

<!-- SECTION:PLAN:BEGIN -->
1. Add taskimplementation/lifecycle.go: key from provider+repository+implement branch; record implementation_started after CreateImplementationBranch with task id/path, base branch, task commit, workflow time; record the submission outcome after SubmitMergeRequest (ready_for_review for complete, awaiting_refiner with MR number/URL, hand-off comment, and current work commit for a partial draft). Use the branch head as the work commit when the model committed no change.
2. Wire both writes into workflow.go at branch creation and in the submission loop.
3. Extend the taskimplementation Temporal test harness with an in-memory lifecycle activity fake (Start/RecordTransition/Read over the pure lifecycle model), registered in place of the real nil-store activities; add default lifecycle mocks to the mocked-activity env and Provider to the workflow inputs that lack it.
4. Add Temporal test-environment tests asserting the started write (MR fields empty), both outcome branches, and a post-run read through lifecycle.read.
5. Run gofmt, go build ./..., and go test ./... with POSTGRES_DSN pointed at the running dev Postgres.
<!-- SECTION:PLAN:END -->

## Implementation Notes

<!-- SECTION:NOTES:BEGIN -->
Wired the implementation agent's lifecycle writes. taskimplementation/lifecycle.go builds the key from provider+repository+implement branch, records implementation_started after CreateImplementationBranch (MR fields absent), and records the submission outcome after SubmitMergeRequest: ready_for_review for complete, awaiting_refiner with MR number/URL, hand-off comment id, and work commit for a partial draft. A no-change partial records the task commit as the branch head.

Tests use an in-memory lifecycle fake registered as lifecycle.start/recordTransition/read, applying the real pure transition model. Added Temporal test-environment coverage for the started write, both outcome branches, the no-change fallback, and a post-run read of ready_for_review. The mocked-activity env stubs the lifecycle writes; workflow inputs now carry the provider.

Verification: go build ./... and go vet on the changed packages pass. go test ./... with POSTGRES_DSN pointed at the running dev Postgres passes, including the lifecycle store integration tests.
<!-- SECTION:NOTES:END -->

## Final Summary

<!-- SECTION:FINAL_SUMMARY:BEGIN -->
The implementation agent now writes lifecycle state at branch creation and after merge request submission. A new taskimplementation/lifecycle.go derives the provider+repository+implement-branch key, records implementation_started with the task id/path, base branch, task commit and workflow time, and records the submission outcome: ready_for_review for a complete implementation, or awaiting_refiner with the MR number/URL, refiner hand-off comment id and work commit for a partial draft. A partial outcome that proposed no change records the task commit as the branch head so the state stays valid and the resume route has a starting point.

Writes go through the shared lifecycle.start and lifecycle.recordTransition activities, so the workflow body stays deterministic and never touches the store. Temporal test-environment tests use an in-memory lifecycle fake that applies the real pure transition model and registers the real activity names. They assert the started write, both outcome branches, the no-change fallback, and a post-run read of ready_for_review through the read path. Existing mocked-activity workflow tests stub the lifecycle writes and now carry the provider in their input.

Verification: go build ./... and go vet on the changed packages pass; go test ./... with POSTGRES_DSN pointed at the dev Postgres passes, including lifecycle store integration tests.
<!-- SECTION:FINAL_SUMMARY:END -->
