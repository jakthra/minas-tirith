---
id: TASK-32.9
title: Verify lifecycle state end-to-end on the dev stack
status: To Do
assignee: []
created_date: '2026-12-06 15:56'
updated_date: '2026-12-06 15:56'
labels:
  - verification
  - lifecycle
milestone: m-0
dependencies:
  - TASK-32.5
  - TASK-32.6
  - TASK-32.7
references:
  - justfile
  - src/internal/worker/taskimplementation/workflow.go
  - src/internal/worker/userstoryreview/mrcomment.go
parent_task_id: TASK-32
type: task
ordinal: 45000
---

## Description

<!-- SECTION:DESCRIPTION:BEGIN -->
The unit and integration tests prove the pieces, but TASK-32 is only satisfied when a real dev-stack run writes and reads the state on a real draft MR. This subtask exercises the implementation and refiner writers together and checks the adoption path against an existing draft MR.
<!-- SECTION:DESCRIPTION:END -->

## Acceptance Criteria
<!-- AC:BEGIN -->
- [ ] #1 On the dev stack, a partial task run reaches a draft MR and a database query shows an `awaiting_refiner` row with the task commit and current work commit
- [ ] #2 After the refiner answers, the row shows `refiner_answer_recorded` with the answer commit and comment id
- [ ] #3 A read-side adoption check against the existing root/Odin!7 draft MR behaves deterministically without crashing or duplicating work
- [ ] #4 The verification steps and commands are recorded on this task
<!-- AC:END -->
