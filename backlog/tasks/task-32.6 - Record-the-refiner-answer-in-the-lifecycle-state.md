---
id: TASK-32.6
title: Record the refiner answer in the lifecycle state
status: To Do
assignee: []
created_date: '2026-12-06 15:56'
updated_date: '2026-12-06 15:56'
labels:
  - lifecycle
  - userstoryreview
milestone: m-0
dependencies:
  - TASK-32.4
references:
  - src/internal/worker/userstoryreview/mrcomment.go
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
- [ ] #1 On the implementation-draft path, after `ApplyTicketUpdates` with `Implementation=true` and before the response comment, the processor records `refiner_answer_recorded` with the answer commit and answer comment id
- [ ] #2 Replaying the same refiner round is a no-op rather than a duplicate transition
- [ ] #3 A refused illegal transition fails the activity with a clear error instead of being coerced
- [ ] #4 Tests cover the refiner round writing the answer state and the illegal-transition failure
<!-- AC:END -->
