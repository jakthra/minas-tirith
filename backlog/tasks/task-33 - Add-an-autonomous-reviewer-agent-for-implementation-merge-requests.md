---
id: TASK-33
title: Add an autonomous reviewer agent for implementation merge requests
status: To Do
assignee: []
created_date: '2026-12-05 12:15'
labels: []
milestone: m-0
dependencies:
  - TASK-32
  - TASK-31
references:
  - src/internal/provider/provider.go
  - src/internal/provider/forgejo.go
  - src/internal/provider/fake.go
  - src/internal/worker/taskimplementation/workflow.go
  - src/internal/worker/taskimplementation/mrsubmission.go
  - src/internal/worker/userstoryreview/mrcomment.go
  - src/README.md
type: feature
ordinal: 36000
---

## Description

<!-- SECTION:DESCRIPTION:BEGIN -->
The implementation and refinement agents now cycle on one draft MR until the work is complete, and TASK-32 gives that cycle a durable lifecycle state. Even with a trustworthy ready-for-review state the system has no independent check of the result: the implementation agent judges its own work, the refiner only answers the implementation's questions, and a human must read every MR. The same model family can also repeat the same mistakes on both sides, so an independent reviewer pass is needed before a human sees the MR.

This ticket adds the autonomous reviewer agent as the consumer of TASK-32's lifecycle state, not another resume mechanism. It must review an implementation MR only once it is ready for review, compare the change against the task body and its acceptance criteria at the implementation commit, and post a structured, evidence-backed review through the provider. The reviewer must be idempotent across worker restarts and re-triggers, must not review stale commits, and must route a request-changes verdict back into the existing implementation/refiner cycle instead of opening parallel work or looping forever. It builds on TASK-31, which produces the ready-for-review MR and completes the partial-implementation cycle.

Scope boundary: the reviewer judges and reports; it does not merge, rewrite the implementation, or replace human approval. Whether an approved MR may auto-merge stays a separate, explicit decision.
<!-- SECTION:DESCRIPTION:END -->

## Acceptance Criteria
<!-- AC:BEGIN -->
- [ ] #1 A documented trigger starts the reviewer workflow when TASK-32's lifecycle state for an `implement/*` MR becomes ready for review; ordinary implementation/refiner commits, comment events, and repeated triggers start no duplicate review
- [ ] #2 The reviewer reads the task file and acceptance criteria at the implementation start commit plus the MR's changed files or diff at the current work commit; it never reviews code from a different commit than the one it records
- [ ] #3 A versioned review prompt returns a validated structured verdict (approve, request changes, or comment-only) with findings that reference file and line and map each acceptance criterion to pass, fail, or not covered
- [ ] #4 The provider client gains the read and write capabilities the review needs (MR diff or changed-file list and review submission, with summary and inline comments where the dev Forgejo supports it), implemented by both Forgejo and the fake
- [ ] #5 The review is posted to the MR with its verdict, findings, and reviewed commit; malformed model output or a provider failure is reported without corrupting lifecycle state or marking the MR reviewed
- [ ] #6 A request-changes verdict is recorded in lifecycle state and hands the MR back into the existing implementation/refiner cycle with a bounded review-round count; the loop stops deterministically when the limit is reached
- [ ] #7 An approve verdict records the reviewed commit and moves lifecycle state to its approved terminal outcome without merging or altering the implementation; a new commit after a review makes the review stale and starts a fresh review round
- [ ] #8 Reviewer runs are idempotent by MR, task, and reviewed commit: a worker restart or duplicate event produces at most one effective review for that commit
- [ ] #9 Existing `implement/*` MRs without lifecycle state are handled deterministically (reviewed through a documented fallback or skipped with a logged reason), never crashing and never reviewing an unknown commit
- [ ] #10 Tests cover trigger and no-duplicate routing, every verdict and its state transition, stale-commit handling, bounded request-changes rounds, missing/corrupt state, provider failures, malformed LLM output, and restart-like idempotency
- [ ] #11 A live dev-stack run shows a ready-for-review implementation MR reviewed end to end, including a request-changes round and a final approve
- [ ] #12 `src/README.md` documents the reviewer agent trigger, review prompt and verdicts, provider capabilities, lifecycle transitions, idempotency, and its boundary from merging and human approval
<!-- AC:END -->
