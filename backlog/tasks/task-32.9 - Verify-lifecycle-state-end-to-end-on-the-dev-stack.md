---
id: TASK-32.9
title: Verify lifecycle state end-to-end on the dev stack
status: Done
assignee:
  - '@opencode'
created_date: '2026-12-06 15:56'
updated_date: '2026-12-06 20:12'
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
modified_files:
  - src/cmd/lifecycleverify/main.go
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
- [x] #1 On the dev stack, a partial task run reaches a draft MR and a database query shows an `awaiting_refiner` row with the task commit and current work commit
- [x] #2 After the refiner answers, the row shows `refiner_answer_recorded` with the answer commit and comment id
- [x] #3 A read-side adoption check against the existing root/Odin!7 draft MR behaves deterministically without crashing or duplicating work
- [x] #4 The verification steps and commands are recorded on this task
<!-- AC:END -->

## Implementation Plan

<!-- SECTION:PLAN:BEGIN -->
1. Confirm the dev stack is up (Forgejo, Postgres with applied migrations, Temporal, listener, worker) and the store tables are empty.
2. Drive one partial implementation task on root/BeanieGenie so the implementation agent opens a draft MR; query implementations to confirm an awaiting_refiner row with task commit + work commit.
3. Let the refiner agent answer the hand-off on that draft MR; re-query to confirm refiner_answer_recorded with the answer commit + comment id.
4. Exercise the read-side adoption path against the existing root/Odin!7 draft MR with facts derived from the MR, reading carefully so it neither crashes, duplicates the MR, nor creates extra work; capture evidence.
5. Record the exact commands and observed rows in the task notes.
<!-- SECTION:PLAN:END -->

## Implementation Notes

<!-- SECTION:NOTES:BEGIN -->
Dev stack: Forgejo (root/BeanieGenie, root/Odin), Postgres (minas-postgres, migrations applied: goose_db_version 0 and 1), Temporal dev, listener and worker all running.

Direct E2E, run 1 (TASK-029, partial by design: missing weather-provider contract): pushed commit 5f4155f8746e61016aab10eda6a73ae798a2c61f to root/BeanieGenie main. taskImplementationWorkflow completed; MR !21 opened; audit rows recorded implementation_started -> awaiting_refiner -> refiner_answer_recorded. Row: implement/task-029-...-5f4155f8746e, task commit 5f4155f..., MR 21, hand-off comment 111, answer commit 334b7babc6c2d6ceb11badbc3a70831e0576b5e3, answer comment 111.

Direct E2E, run 2 (TASK-030, partial by design: missing SMS gateway contract): pushed commit 5608a2178aab41041325989f97615a2892b1f2a4. Polling query captured the row while still awaiting_refiner: status=awaiting_refiner, task_commit=5608a2178aab41041325989f97615a2892b1f2a4, work_commits={5608a2178aab41041325989f97615a2892b1f2a4}, mr_number=22, handoff_comment_id=115, handoff_round=1. After the refiner answered, the same row read: status=refiner_answer_recorded, refiner_answer_commit=8a6f1e44b295c2e2e00a9ae097019b7736b03408, refiner_answer_comment_id=115.

Queries used: podman exec minas-postgres psql -U minas -d minas_tirith -At -F'|' -c "SELECT status,task_id,task_commit,work_commits,mr_number,handoff_comment_id,handoff_round,refiner_answer_commit,refiner_answer_comment_id FROM implementations WHERE task_id='TASK-030';"

Adoption check against existing root/Odin!7 (pre-store draft MR !7, TASK-006, hand-off comment 107 answered by comment 108, head e76e3c0690730fe52e0f1e6aa9eb11f5092e123c): derived facts from the real MR via the Forgejo API and ran the adoption path against a scratch database: go run ./cmd/lifecycleverify -dsn 'postgres://minas:minas@localhost:5432/minas_tirith?sslmode=disable' -token $TOKEN -repo root/Odin -mr 7 -head-sha e76e3c... -handoff 107 -answer 108. It derived status=refiner_answer_recorded, task_commit=0d643e72f52d; a second identical adoption was a content no-op: rows=1 audit_rows=1. No provider writes: Odin MRs stayed at 6 and branches at 6. The check created and dropped its scratch database; dev DB untouched by it (2 E2E rows, 6 audit rows, 0 scratch databases).

Tests: POSTGRES_DSN=postgres://minas:minas@localhost:5432/minas_tirith?sslmode=disable go test -count=1 ./internal/worker/lifecycle/ -> ok. go build ./... -> ok; gofmt clean.
<!-- SECTION:NOTES:END -->

## Final Summary

<!-- SECTION:FINAL_SUMMARY:BEGIN -->
Verified the lifecycle state end to end on the running dev stack. Two by-design partial task runs (TASK-029 missing a weather-provider contract, TASK-030 missing an SMS gateway contract) opened draft MRs !21 and !22; polling captured TASK-030 while awaiting_refiner with its task commit, work commit, MR and hand-off comment, then after the refiner answered captured refiner_answer_recorded with the answer commit and comment id. Adoption was exercised against the real root/Odin!7 draft MR: facts derived from the MR produced refiner_answer_recorded (task commit 0d643e72f52d) in a scratch database, a second identical adoption was a no-op (1 row, 1 audit row), and Odin's 6 MRs and 6 branches were unchanged. The lifecycle integration tests pass against the dev Postgres. Added src/cmd/lifecycleverify, a small dev-stack harness that derives facts from a real MR and runs adoption against a disposable scratch database.
<!-- SECTION:FINAL_SUMMARY:END -->
