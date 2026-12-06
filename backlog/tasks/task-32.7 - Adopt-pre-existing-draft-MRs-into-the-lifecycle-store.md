---
id: TASK-32.7
title: Adopt pre-existing draft MRs into the lifecycle store
status: To Do
assignee: []
created_date: '2026-12-06 15:56'
updated_date: '2026-12-06 15:56'
labels:
  - lifecycle
  - migration-safety
milestone: m-0
dependencies:
  - TASK-32.3
  - TASK-32.4
references:
  - src/internal/worker/taskimplementation/workflow.go
  - src/internal/worker/userstoryreview/mrcomment.go
parent_task_id: TASK-32
type: feature
ordinal: 43000
---

## Description

<!-- SECTION:DESCRIPTION:BEGIN -->
Draft MRs created before the store exists, or a lost first write, must not crash a run or cause a duplicate MR. This subtask implements the documented fallback: when a writer targets a key with no row, derive an adopted state from what the MR proves, insert it, then apply the transition. Existing root/Odin!7 draft MRs are the concrete case.
<!-- SECTION:DESCRIPTION:END -->

## Acceptance Criteria
<!-- AC:BEGIN -->
- [ ] #1 A write to a key with no row adopts a state from MR facts (task id from title, head and base branches, task commit from the implement branch, answered hand-off markers), inserts it, and applies the requested transition
- [ ] #2 Adoption never fails the run, reverts committed work, or creates a second MR
- [ ] #3 Inconsistent or unknown-version rows are refused with a clear error and are never guessed
- [ ] #4 Tests cover adoption of a missing key, adoption against an existing draft MR shape, and corrupt/unknown-version refusal
<!-- AC:END -->
