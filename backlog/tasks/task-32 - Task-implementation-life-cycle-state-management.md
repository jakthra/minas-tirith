---
id: TASK-32
title: Task implementation life-cycle state management
status: To Do
assignee: []
created_date: '2026-12-05 12:12'
labels: []
milestone: m-0
dependencies: []
references:
  - src/internal/provider/provider.go
  - src/internal/worker/taskimplementation/workflow.go
  - src/internal/worker/taskimplementation/mrsubmission.go
  - src/internal/worker/taskimplementation/mr.go
  - src/internal/worker/userstoryreview/mrcomment.go
  - src/internal/worker/backlog/backlog.go
type: feature
ordinal: 35000
---

## Description

<!-- SECTION:DESCRIPTION:BEGIN -->
The implementation and refiner agents now hand work back and forth on one draft MR, but no durable lifecycle state exists. Each trigger sees only a commit, branch, and MR; workflow inputs, results, and in-memory state disappear with the execution. The MR carries free-form title/description text and a draft flag, not structured state. As a result the system cannot reliably answer: which task commit started this implementation, which work commit is current, is the MR awaiting the refiner, was a refiner answer already consumed, or is the implementation ready for review?

Without that state the TASK-31 resume path has to guess from branch names, comment markers, or commit messages, which risks reprocessing a hand-off, resuming against the wrong task commit, or opening a duplicate MR. The same gap makes the whole implementation/refinement cycle hard to observe and recover after a worker restart.

This ticket owns the state model and its durable storage, not the resume workflow itself. Settle a versioned lifecycle state for one task implementation, choose the source of truth (a machine-readable marker in the MR description or body, a dedicated marker comment on the MR, or another documented store), and define who writes it and when. The store must survive worker restarts and human edits, tolerate concurrent updates, and expose enough information for the resume route to act without guessing.
<!-- SECTION:DESCRIPTION:END -->

## Acceptance Criteria
<!-- AC:BEGIN -->
- [ ] #1 A documented, versioned lifecycle state model covers at least: implementation started, awaiting refiner, refiner answer recorded, implementation resumed, ready for review, and terminal failure
- [ ] #2 The state records the repository and MR or branch identifiers, task id and path, the task commit the implementation started from, the base branch, the implement branch, the current implementation work commit(s), the latest refiner answer commit or comment, and the last update
- [ ] #3 The state source of truth is chosen and documented with a rationale; the writer, ownership, and update points are explicit; human edits to the MR description and concurrent updates have defined behavior
- [ ] #4 A provider or package API reads and writes the state with validation; missing, corrupt, unknown-version, or hand-edited state is handled without losing work or creating an inconsistent MR
- [ ] #5 State survives a worker restart and can be read by a new workflow or event without relying on in-memory workflow state or guessing from branch names alone
- [ ] #6 A draft MR created by the implementation agent exposes enough state for the TASK-31 resume route to identify the task commit and current work commit and decide whether a refiner answer is pending
- [ ] #7 Existing draft MRs that carry no state are handled deterministically: ignored or adopted through a documented fallback, never crashing or duplicating work
- [ ] #8 Tests cover state round-trip, every transition, missing and corrupt and hand-edited state, concurrent updates, and recovery through a restart-like read
- [ ] #9 A live dev-stack run shows the state written and read on a real draft MR
- [ ] #10 src/README.md documents the state model, its source of truth, and the lifecycle transitions
<!-- AC:END -->
