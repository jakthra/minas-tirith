---
id: TASK-32.5
title: Record lifecycle state from the implementation agent
status: To Do
assignee: []
created_date: '2026-12-06 15:56'
updated_date: '2026-12-06 15:56'
labels:
  - lifecycle
  - taskimplementation
milestone: m-0
dependencies:
  - TASK-32.4
references:
  - src/internal/worker/taskimplementation/workflow.go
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
- [ ] #1 The workflow records `implementation_started` after `CreateImplementationBranch`, keyed by provider + repository + implement branch, with MR fields empty
- [ ] #2 After `SubmitMergeRequest` the workflow records `ready_for_review` for a complete outcome, or `awaiting_refiner` for a partial draft outcome with MR number, hand-off comment id, and work commit
- [ ] #3 A successful transition is observable through the lifecycle read activity after the implementation run
- [ ] #4 Temporal test-environment tests assert the started write and both outcome branches
<!-- AC:END -->
