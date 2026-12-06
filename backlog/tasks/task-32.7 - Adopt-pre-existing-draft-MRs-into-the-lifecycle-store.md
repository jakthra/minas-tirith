---
id: TASK-32.7
title: Adopt pre-existing draft MRs into the lifecycle store
status: Done
assignee:
  - '@jakobthrane'
created_date: '2026-12-06 15:56'
updated_date: '2026-12-06 20:04'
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
- [x] #1 A write to a key with no row adopts a state from MR facts (task id from title, head and base branches, task commit from the implement branch, answered hand-off markers), inserts it, and applies the requested transition
- [x] #2 Adoption never fails the run, reverts committed work, or creates a second MR
- [x] #3 Inconsistent or unknown-version rows are refused with a clear error and are never guessed
- [x] #4 Tests cover adoption of a missing key, adoption against an existing draft MR shape, and corrupt/unknown-version refusal
<!-- AC:END -->

## Implementation Plan

<!-- SECTION:PLAN:BEGIN -->
1. Add the adoption surface to the lifecycle model: AdoptionFacts (the facts an existing draft MR proves: task id/path, base branch, task commit derived from the implement branch when not given, MR number/url, work commits, hand-off comment/round, refiner answer) plus a pure State() that derives the proven pre-transition status (implementation_started, awaiting_refiner, or refiner_answer_recorded) and validates it. 2. Add Store.AdoptAndRecord: one transaction that inserts the derived state with ON CONFLICT DO NOTHING when the key has no row, then applies the requested transition with the existing CAS + audit write. A missing row is adopted; an existing corrupt/unknown-version row is still refused, never guessed. 3. Add the lifecycle.adopt activity and register it in both agent templates. 4. Use adoption as the writers' fallback: the implementation outcome write adopts an implementation_started state from the task facts when its row was lost; the refiner answer write adopts awaiting_refiner from the draft MR facts (MR number/url from FindRefinement, task commit from the implement branch, work commit = the answer commit, hand-off = the comment being answered). 5. Expose MRURL on FindRefinementOutput so the refiner adoption can prove the MR. 6. Tests: pure derivation for a draft-MR shape and a lost-start shape; store integration for adoption of a missing key, adoption then transition, idempotent replay, and refusal of a corrupt/unknown-version row; workflow test for the refiner answering a draft MR with no lifecycle row; update the in-memory fakes with Adopt. 7. Run go test ./... (Postgres tests skip without POSTGRES_DSN; start the dev database to run the store tests).
<!-- SECTION:PLAN:END -->

## Implementation Notes

<!-- SECTION:NOTES:BEGIN -->
Implemented the adoption fallback. lifecycle.AdoptionFacts derives the proven pre-transition state (implementation_started, awaiting_refiner, or refiner_answer_recorded), deriving the task commit from the implement branch's embedded short SHA when it is not supplied. Store.AdoptAndRecord inserts the derived state with ON CONFLICT DO NOTHING when the key has no row, audits the adoption, then applies the requested transition with the existing CAS + audit write in the same transaction; an existing row is never overwritten and a corrupt/unknown-version row is still refused. Added the lifecycle.adopt activity, registered by both templates, and made both writers use it: the implementation outcome (lost start write) and the refiner answer (pre-store draft MRs). FindRefinementOutput now exposes MRURL for the refiner adoption. Tests: pure derivation/refusal, store adoption round-trip and replay, existing row untouched, corrupt/unknown-version refusal, concurrent adopters, and a userstoryreview workflow test that answers a draft MR with no lifecycle row. The implementation-outcome adoption is covered by the existing writer tests now going through lifecycle.adopt; the pre-store draft-MR live check is TASK-32.9. Proof: go test ./internal/worker/lifecycle ./internal/worker/taskimplementation ./internal/worker/userstoryreview (with POSTGRES_DSN from src/.env) and -race on the same packages pass; go test ./... passes except internal/config tests that fail only when src/.env is sourced into the test environment (they pass without it).
<!-- SECTION:NOTES:END -->

## Final Summary

<!-- SECTION:FINAL_SUMMARY:BEGIN -->
Pre-existing draft MRs (and a lost first write) are now adopted into the Postgres lifecycle store instead of failing a writer on a missing row.

What changed:
- lifecycle.AdoptionFacts + State() derive the state an existing MR proves: task id/path, base branch, MR number/URL, work commits, hand-off comment/round, prior refiner answer, and the task commit from the implement branch's embedded short SHA. Facts that cannot be proven are refused.
- Store.AdoptAndRecord inserts the derived state with ON CONFLICT DO NOTHING when the key has no row, audits the adoption, then applies the requested transition with the existing CAS + audit write in one transaction. An existing row is never rewritten; corrupt or unknown-version rows are still refused. Concurrent adopters yield to the winner and replay idempotently.
- New lifecycle.adopt activity registered by both agent templates. The implementation outcome write uses it as its lost-start fallback; the refiner answer write uses it so a pre-store draft MR (root/Odin!7, TASK-006) is adopted from its MR facts before the answer is recorded. FindRefinementOutput now carries the MR URL.

Verification:
- go test ./internal/worker/lifecycle ./internal/worker/taskimplementation ./internal/worker/userstoryreview with POSTGRES_DSN (src/.env), plus -race on the same packages: pass.
- New tests: pure fact derivation/refusal and answered-hand-off state; store adoption round-trip, replay, existing-row-untouched, corrupt/unknown-version refusal, concurrent adopters; userstoryreview workflow answering a draft MR with no lifecycle row.
- go test ./... passes except internal/config tests, which fail only when src/.env is sourced into the test environment (they pass without it).

Not in this subtask: live verification against the root/Odin!7 draft MR (TASK-32.9) and the resume consumer (TASK-31).
<!-- SECTION:FINAL_SUMMARY:END -->
