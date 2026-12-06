---
id: TASK-32.6
title: Record the refiner answer in the lifecycle state
status: Done
assignee:
  - '@opencode'
created_date: '2026-12-06 15:56'
updated_date: '2026-12-06 19:52'
labels:
  - lifecycle
  - userstoryreview
milestone: m-0
dependencies:
  - TASK-32.4
references:
  - src/internal/worker/userstoryreview/mrcomment.go
modified_files:
  - src/internal/worker/userstoryreview/mrcomment.go
  - src/internal/worker/userstoryreview/mrcomment_test.go
  - src/internal/worker/userstoryreview/lifecycle_test.go
  - src/internal/worker/userstoryreview/userstoryreview_test.go
  - src/internal/worker/lifecycle/state_test.go
parent_task_id: TASK-32
type: feature
ordinal: 42000
---

## Description

<!-- SECTION:DESCRIPTION:BEGIN -->
When the refiner answers an implementation-draft hand-off, the lifecycle state must stop showing `awaiting_refiner`; otherwise the TASK-31 resume route would reprocess an answer already consumed. This subtask records the answer commit and comment id in the same run, after the ticket update is applied and before the response is posted.
<!-- SECTION:DESCRIPTION:END -->

## Acceptance Criteria
<!-- AC:BEGIN -->
- [x] #1 On the implementation-draft path, after `ApplyTicketUpdates` with `Implementation=true` and before the response comment, the processor records `refiner_answer_recorded` with the answer commit and answer comment id
- [x] #2 Replaying the same refiner round is a no-op rather than a duplicate transition
- [x] #3 A refused illegal transition fails the activity with a clear error instead of being coerced
- [x] #4 Tests cover the refiner round writing the answer state and the illegal-transition failure
<!-- AC:END -->

## Implementation Plan

<!-- SECTION:PLAN:BEGIN -->
1. Add a refiner-answer lifecycle write to the userstoryreview MR comment workflow: after ApplyTicketUpdates on the implementation-draft path and before the response comment, record refiner_answer_recorded with the answer commit (applied.CommitSHA) and answer comment id (rc.ID), keyed by provider + repository + implement branch. 2. Add a package-local fake lifecycle activity set and a test-env variant so workflow tests replace the nil-store activities, mirroring taskimplementation. 3. Update the implementation hand-off workflow test to seed awaiting_refiner and assert the recorded answer state; add a terminal-state test proving an illegal transition fails the workflow with a clear error before the response is posted. 4. Run gofmt, go vet, focused tests, then the full suite.
<!-- SECTION:PLAN:END -->

## Implementation Notes

<!-- SECTION:NOTES:BEGIN -->
Implemented the refiner-answer write on the implementation-draft path in MrCommentProcessorWorkflow: after ApplyTicketUpdates and before the response comment, the workflow calls lifecycle.recordTransition with refiner_answer_recorded, the answer commit, and the answered hand-off comment id, keyed by provider + repository + implement branch. Added a package-local fake lifecycle set and test-env helper so workflow tests replace the nil-store lifecycle activities. The implementation hand-off test now seeds awaiting_refiner and asserts the recorded answer and read-back state; a terminal ready_for_review seed proves the illegal transition fails the run with the graph's clear error and no success response; a model test proves the same refiner-answer transition replays as a no-op. go vet and the full go test ./... suite pass.
<!-- SECTION:NOTES:END -->

## Final Summary

<!-- SECTION:FINAL_SUMMARY:BEGIN -->
The refiner now records the answered hand-off in the lifecycle state. On the implementation-draft path, after ApplyTicketUpdates commits the task change and before the response comment, MrCommentProcessorWorkflow calls the shared lifecycle recordTransition activity with refiner_answer_recorded, the answer commit, and the answered comment id, keyed by provider + repository + implement branch. A package-local fake lifecycle set and test-env helper replace the nil-store activities in workflow tests; the implementation hand-off test seeds awaiting_refiner and asserts the recorded answer plus read-back state, and a ready_for_review seed proves an illegal transition fails the run with the graph's clear error before any success response. A model test proves the same refiner-answer transition replays as a no-op. Verification: go vet on both packages and go test ./... -count=1 pass; no live-stack run (TASK-32.9). Follow-ups: adoption of missing rows is TASK-32.7; the resume route remains TASK-31.
<!-- SECTION:FINAL_SUMMARY:END -->
