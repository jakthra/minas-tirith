---
id: TASK-31
title: Resume implementation on the draft MR after the refiner answers the hand-off
status: Done
assignee:
  - '@agent'
created_date: '2026-12-05 12:09'
updated_date: '2026-12-06 20:24'
labels: []
milestone: m-0
dependencies:
  - TASK-30
  - TASK-32
references:
  - src/internal/worker/taskimplementation/template.go
  - src/internal/worker/taskimplementation/workflow.go
  - src/internal/worker/taskimplementation/mrsubmission.go
  - src/internal/worker/userstoryreview/mrcomment.go
  - src/internal/worker/backlog/backlog.go
modified_files:
  - src/README.md
  - src/internal/provider/fake.go
  - src/internal/provider/forgejo.go
  - src/internal/provider/forgejo_test.go
  - src/internal/provider/provider.go
  - src/internal/worker/backlog/backlog.go
  - src/internal/worker/taskimplementation/mrsubmission.go
  - src/internal/worker/taskimplementation/taskimplementation_test.go
  - src/internal/worker/taskimplementation/template.go
  - src/internal/worker/taskimplementation/workflow.go
  - src/internal/worker/userstoryreview/mrcomment_activities.go
  - src/internal/worker/taskimplementation/resume_test.go
type: bug
ordinal: 34000
---

## Description

<!-- SECTION:DESCRIPTION:BEGIN -->
TASK-30 made the refiner pick up the @refiner hand-off on an implementation draft MR: the refiner answers the open questions in the task file and commits that task to the MR's `implement/*` branch. The implementation agent then does nothing. Its trigger deliberately declines every commit on an agent branch (`backlog.IsAgentBranch`, used by the taskimplementation routing and `CheckCommit`), so the refiner's commit is filtered out exactly like the implementation agent's own commits. The draft MR therefore stays partial and the promised "implementation can be completed on this branch" still does not happen — the hand-off now leads to a refined task file instead of a dead comment, but not to a completed implementation.

Live evidence from TASK-30 verification on the dev stack: root/Odin!7 is the draft MR for TASK-006. Refiner response comment 108 and commit e76e3c069073 updated `backlog/tasks/task-006 - Add-smoke-test-and-formatting-checks.md` on `implement/task-006-add-smoke-test-and-formatting-checks-0d643e72f52d`. The commit webhook was delivered, but both `taskImplementationWorkflow` and `userStoryReviewWorkflow` skipped it as an agent-branch commit. No implementation run resumed, and the MR still carries only the earlier partial work.

The fix must close the loop without making the agents re-trigger on their own implementation commits: a refinement commit on an `implement/*` draft MR is a deliberate hand-off from the refiner back to the implementation agent, while ordinary implementation commits on that branch remain agent output that must not start anything. The resumed run must work against the existing MR branch, reuse the existing draft MR instead of opening a duplicate, and handle a still-partial outcome by continuing the hand-off cycle rather than dead-ending it.
<!-- SECTION:DESCRIPTION:END -->

## Acceptance Criteria
<!-- AC:BEGIN -->
- [x] #1 After the refiner commits an answered task to an implementation draft MR branch, the implementation agent runs for that MR's task against the MR branch and commits its implementation work there (or reports a new partial outcome with updated questions)
- [x] #2 The existing draft MR is reused and updated; a resumed run never opens a duplicate MR for the same task and branch
- [x] #3 When the resumed implementation is complete, the MR is no longer a draft (or is otherwise made ready for review) through a provider capability that actually works on the dev Forgejo
- [x] #4 A still-partial resumed implementation can hand off to the refiner again on the same MR, so the cycle continues without a dead end or an agent restart loop
- [x] #5 Ordinary implementation commits on implement/* branches still start no agent; only a refiner/implementation hand-off resumes work
- [x] #6 Tests cover the routing decision, a resumed implementation round in the Temporal test environment, reuse of the existing MR, MR readiness on completion, the still-partial hand-off cycle, and the no-retrigger non-regression
- [x] #7 A live dev-stack run starting from a partial draft MR shows the refiner answer followed by a resumed implementation on the same MR
- [x] #8 src/README.md documents the complete hand-off cycle: partial implementation -> refiner answer -> resumed implementation -> ready MR (or repeated hand-off)
<!-- AC:END -->

## Implementation Plan

<!-- SECTION:PLAN:BEGIN -->
1. Add a shared refiner-answer commit marker and a provider UpdateMergeRequest capability (PATCH title/body) that marks an existing MR ready by removing the draft marker.
2. Route a refiner-answer commit on implement/* to a resume input; keep ordinary implement/* commits declined.
3. Extend taskImplementationWorkflow to read and verify the lifecycle state, move refiner_answer_recorded -> implementation_resumed, rerun the implementation against the existing branch/task, reuse the MR (never create a duplicate), and transition to ready_for_review or awaiting_refiner.
4. Cover routing, resumed Temporal round, MR reuse/readiness, still-partial second hand-off, and no-retrigger in tests.
5. Document the full cycle in src/README.md and verify live on the dev stack against the existing TASK-030 draft MR.
<!-- SECTION:PLAN:END -->

## Implementation Notes

<!-- SECTION:NOTES:BEGIN -->
Implemented the resume route: a shared refiner-answer commit marker, a provider `UpdateMergeRequest` capability, trigger routing for only that marker on `implement/*`, lifecycle-backed resume verification, reuse of the existing branch/MR, and ready/partial outcome transitions. `go test ./...` passes. Dev-stack verification: replaying the recorded refiner answer commit for TASK-029 through the live listener/worker resumed MR !21 on the same branch and completed it, leaving the title `Implement TASK-029: ...`, not a draft, and the DB row `ready_for_review`; a resume of TASK-030 stayed partial, updated MR !22 again, posted hand-off comment 119, and moved the row to `awaiting_refiner` round 2. Follow-up TASK-34 records the refiner-cannot-answer/user-input gap discovered during review.
<!-- SECTION:NOTES:END -->

## Final Summary

<!-- SECTION:FINAL_SUMMARY:BEGIN -->
A refiner answer on an implement/* draft MR now resumes the implementation on that same branch and merge request. The refiner-answer commit carries a shared marker, only that marker on an implement/* branch routes to the resume input, and the workflow verifies the commit against the lifecycle state (`refiner_answer_recorded`) before doing work. The resumed run reads the refined task at the answer commit, implements it on the existing branch, updates the same MR through the new provider `UpdateMergeRequest` capability, and records `ready_for_review` or `awaiting_refiner` (with a fresh hand-off comment) so the cycle can continue. `go test ./...` passes, including routing, MR reuse/readiness, still-partial second hand-off, and no-retrigger tests. Live dev-stack verification resumed TASK-029 from its recorded refiner answer via a real listener webhook to a completed, non-draft MR !21, and resumed TASK-030 as still partial on MR !22 with a new hand-off and `awaiting_refiner` round 2. Follow-up TASK-34 tracks the uncovered refiner-cannot-answer/user-input state.
<!-- SECTION:FINAL_SUMMARY:END -->
