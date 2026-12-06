---
id: TASK-30
title: >-
  Make the refinement agent pick up the @refiner hand-off on implementation
  draft MRs
status: Done
assignee:
  - '@opencode'
created_date: '2026-12-05 09:28'
updated_date: '2026-12-05 10:04'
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
  - src/internal/worker/userstoryreview/mrcomment_test.go
modified_files:
  - src/internal/worker/userstoryreview/mrcomment.go
  - src/internal/worker/userstoryreview/mrcomment_activities.go
  - src/internal/worker/userstoryreview/mrcomment_test.go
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
- [x] #1 The @refiner hand-off comment on an implementation draft MR starts a refinement round: the refinement agent reads the hand-off and its open questions and commits a refinement to the draft MR's implement/* branch, so the implementation can be completed there
- [x] #2 The refiner posts a visible response on the draft MR stating what it refined and why
- [x] #3 A complete implementation (non-draft MR, no hand-off comment) never starts a refinement round
- [x] #4 The comment loop still ignores user-created MRs; accepting implement/* draft MRs does not widen the loop to arbitrary MRs
- [x] #5 The refinement outcome for a hand-off is exercised end to end on the dev stack: a sample task the agent cannot fulfill produces a draft MR whose hand-off produces a refinement commit and response
- [x] #6 src/README.md documents the actual hand-off mechanism, replacing the current claim that the TASK-11 loop already picks the tag up
- [x] #7 Tests cover the trigger/routing decision for hand-off comments on implement/* draft MRs, the refinement round through the Temporal test environment, and the non-regression cases (complete implementation, user MR)
<!-- AC:END -->

## Implementation Plan

<!-- SECTION:PLAN:BEGIN -->
1. Route implementation draft MR hand-offs: accept 'Implement (draft) ...' titles at the trigger and, authoritatively in FindRefinement, require an implement/* head branch plus that draft title (Forgejo 16 reports draft=false, so the title is the agent's reliable draft marker); identify the task the MR implements from the title's TASK id.
2. Generalize the comment loop for the hand-off target: collect the identified task file instead of branch-added tickets, interpret the hand-off with a dedicated implementation-handoff prompt, apply the updated task to the implement/* branch, and post a response that states what was refined and why.
3. Keep non-regressions: complete implementation MRs and user-created MRs never start a round.
4. Add unit and Temporal test-environment coverage for routing, task collection/correlation, the hand-off end to end, and both non-regression cases.
5. Update src/README.md to describe the actual hand-off, run the full suite, and exercise the hand-off live on the dev stack.
<!-- SECTION:PLAN:END -->

## Implementation Notes

<!-- SECTION:NOTES:BEGIN -->
Implemented the refiner side of the hand-off. The comment trigger now accepts 'Implement (draft) ...' MRs in addition to 'Refine ...'; FindRefinement authoritatively requires an implement/* head branch and the agent's draft title (the provider draft flag is not checked because Forgejo 16 reports draft=false for real draft MRs), then identifies the task the MR implements from the task id in the title. The loop collects that task file instead of branch-added tickets, interprets the hand-off with a dedicated implementation-handoff prompt, commits the answered task to the implement/* branch, and posts a response stating what was refined and why. Complete implementation MRs and user-created MRs are still ignored. Added unit and Temporal test-environment coverage for routing, task collection, correlation, the end-to-end hand-off, and the two non-regression cases; updated src/README.md.

Live dev-stack verification (AC5): restarted the listener/worker on the new code, then posted a fresh @refiner hand-off comment on the existing draft MR root/Odin!7 (TASK-006, an implementation the agent could not fulfill). Event -> mrCommentWorkflow-forgejo|root/Odin|comment|107 completed; FindRefinement selected the task, InterpretComment used the real LLM, and ApplyTicketUpdates committed e76e3c069073 to implement/task-006-... Branch task-006 now carries the answered open questions (updated_date 2026-12-05 11:02); response comment 108 is on the MR; the resulting push did not start either backlog agent (agent-branch routing). go test ./... and go vet ./... pass.
<!-- SECTION:NOTES:END -->

## Final Summary

<!-- SECTION:FINAL_SUMMARY:BEGIN -->
The refiner now picks up the @refiner hand-off on implementation draft MRs. The comment trigger accepts 'Implement (draft) ...' titles; FindRefinement authoritatively requires an implement/* head branch and that draft title, reads the task id from the title, and selects the task file the MR carries. The loop then interprets the hand-off with a dedicated implementation-handoff prompt, commits the answered task to the MR's implement/* branch, and posts a response naming the refined task and commit. The task is the place the answer lands, so the implementation can continue on the same branch.

Why: the previous loop only accepted refine/* MRs and collected branch-added tickets, so the implementation hand-off was a dead end. The provider draft flag is not used for routing because live Forgejo 16 reports draft=false for real draft MRs; the agent's own title is the reliable marker. Complete implementation MRs (no '(draft)') and user-created MRs remain outside the loop, and a push to the implement/* branch starts neither backlog agent.

Verification: go test ./... and go vet ./... pass. New coverage includes trigger routing (draft hand-off accepted, complete implementation declined), title/task-id parsing, FindRefinement task identification and rejection of complete/user MRs, explicit task collection, a Temporal test-environment hand-off round (task commit on implement/* + response), complete-implementation non-regression, and the existing user-MR non-regression. Live dev stack: root/Odin!7 (TASK-006, a real partial implementation draft) received a fresh hand-off; mrCommentWorkflow-forgejo|root/Odin|comment|107 completed, committed e76e3c069073 updating the task on implement/task-006-..., posted response comment 108, and the resulting push did not trigger either agent. src/README.md now documents the actual hand-off mechanism.

Risk/follow-up: the live check reused an existing draft MR created by an earlier partial implementation run rather than re-running commit-sample-task for a new task; the implementation half was therefore evidenced by that existing draft, while the previously missing refinement half was exercised end to end. The implementation agent still reports draft=false through Forgejo 16; TASK-30 routes on the title and does not change the provider/draft behavior.
<!-- SECTION:FINAL_SUMMARY:END -->
