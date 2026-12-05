---
id: TASK-30
title: >-
  Make the refinement agent pick up the @refiner hand-off on implementation
  draft MRs
status: In Progress
assignee:
  - '@opencode'
created_date: '2026-12-05 09:28'
updated_date: '2026-12-05 09:39'
labels: []
milestone: m-0
dependencies:
  - TASK-24
references:
  - src/internal/worker/userstoryreview/mrcomment.go
  - src/internal/worker/userstoryreview/mrcomment_activities.go
  - src/internal/worker/taskimplementation/mr.go
  - src/internal/worker/taskimplementation/mrsubmission.go
  - src/README.md
type: bug
ordinal: 33000
---

## Description

<!-- SECTION:DESCRIPTION:BEGIN -->
TASK-3 AC3 requires the implementation agent to include the refiner agent for further refinement when it cannot fulfill a task (AC2 condition). TASK-24 delivers its half: on a partial outcome, SubmitMergeRequest opens a draft MR and posts a comment tagging @refiner (RefinerAgentHandle) with the reason and open questions. The refiner's half never happens: the hand-off is a dead end today.

Two gates in the refinement agent decline the very MR the hand-off is posted on:
- MrCommentInputFromEvent (src/internal/worker/userstoryreview/mrcomment.go) starts the comment loop only for titles matching IsRefinementTitle, i.e. prefix "Refine " — the implementation draft MR is titled "Implement (draft) <TASK-ID>: ..." (taskimplementation/mr.go buildMergeRequestTitle).
- FindRefinement (src/internal/worker/userstoryreview/mrcomment_activities.go) is the authoritative check and proceeds only when the MR head branch has prefix refine/ — the implementation MR head is implement/<task-slug>-<short-sha>.

Even past those gates the loop's semantics do not map: CollectTickets gathers the backlog/tasks files the MR head branch adds over base, but an implement/* branch carries code changes, not refinement tickets. So the loop cannot refine an implementation MR by rewriting "the MR's tickets".

Open design question the implementer must settle: where the refiner's answer lands so the implementation can be completed. The natural option is updating the task file (it exists on the implement/* branch, which was cut from the task commit) with the open questions answered, then a response comment on the MR; alternatives (answer-only comment, new refine branch) must at least close the loop the hand-off comment promises: "Please refine the task with these questions answered, so the implementation can be completed on this branch."

The scope is the refinement side of the hand-off; the implementation agent (taskimplementation) is done. Also fix src/README.md's draft/refiner fallback section: it claims the TASK-11 comment loop "picks it up and runs a refinement round on the MR's branch", which is currently false.

Note for verification: the full implementation flow (task commit -> MR) has never been verified live on the dev stack since TASK-23/24/26 landed — TASK-25's live run predates the real workflow body. A live hand-off check on the dev stack (just commit-sample-task with an unfulfillable task) is the strongest evidence here.
<!-- SECTION:DESCRIPTION:END -->

## Acceptance Criteria
<!-- AC:BEGIN -->
- [ ] #1 The @refiner hand-off comment on an implementation draft MR starts a refinement round: the refinement agent reads the hand-off and its open questions and commits a refinement to the draft MR's implement/* branch, so the implementation can be completed there
- [ ] #2 The refiner posts a visible response on the draft MR stating what it refined and why
- [ ] #3 A complete implementation (non-draft MR, no hand-off comment) never starts a refinement round
- [ ] #4 The comment loop still ignores user-created MRs; accepting implement/* draft MRs does not widen the loop to arbitrary MRs
- [ ] #5 The refinement outcome for a hand-off is exercised end to end on the dev stack: a sample task the agent cannot fulfill produces a draft MR whose hand-off produces a refinement commit and response
- [ ] #6 src/README.md documents the actual hand-off mechanism, replacing the current claim that the TASK-11 loop already picks the tag up
- [ ] #7 Tests cover the trigger/routing decision for hand-off comments on implement/* draft MRs, the refinement round through the Temporal test environment, and the non-regression cases (complete implementation, user MR)
<!-- AC:END -->

## Implementation Plan

<!-- SECTION:PLAN:BEGIN -->
1. Route implementation draft MR hand-offs: accept 'Implement (draft) ...' titles at the trigger and, authoritatively in FindRefinement, require an implement/* head branch on a draft MR; identify the task file the MR implements from its title id.
2. Generalize the comment loop for the hand-off target: collect the identified task file instead of added ticket files, interpret the hand-off with an implementation-handoff prompt, apply the updated task to the implement/* branch, and post a response that states what was refined and why.
3. Keep non-regressions: complete implementation MRs and user-created MRs never start a round.
4. Add unit and Temporal test-environment coverage for routing, task collection/interpretation/apply, hand-off end to end, and both non-regression cases.
5. Update src/README.md to describe the actual hand-off and run the full test suite; attempt the dev-stack live check if the environment is available.
<!-- SECTION:PLAN:END -->
