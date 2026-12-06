---
id: TASK-31
title: Resume implementation on the draft MR after the refiner answers the hand-off
status: To Do
assignee: []
created_date: '2026-12-05 12:09'
updated_date: '2026-12-05 12:12'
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
- [ ] #1 After the refiner commits an answered task to an implementation draft MR branch, the implementation agent runs for that MR's task against the MR branch and commits its implementation work there (or reports a new partial outcome with updated questions)
- [ ] #2 The existing draft MR is reused and updated; a resumed run never opens a duplicate MR for the same task and branch
- [ ] #3 When the resumed implementation is complete, the MR is no longer a draft (or is otherwise made ready for review) through a provider capability that actually works on the dev Forgejo
- [ ] #4 A still-partial resumed implementation can hand off to the refiner again on the same MR, so the cycle continues without a dead end or an agent restart loop
- [ ] #5 Ordinary implementation commits on implement/* branches still start no agent; only a refiner/implementation hand-off resumes work
- [ ] #6 Tests cover the routing decision, a resumed implementation round in the Temporal test environment, reuse of the existing MR, MR readiness on completion, the still-partial hand-off cycle, and the no-retrigger non-regression
- [ ] #7 A live dev-stack run starting from a partial draft MR shows the refiner answer followed by a resumed implementation on the same MR
- [ ] #8 src/README.md documents the complete hand-off cycle: partial implementation -> refiner answer -> resumed implementation -> ready MR (or repeated hand-off)
<!-- AC:END -->
