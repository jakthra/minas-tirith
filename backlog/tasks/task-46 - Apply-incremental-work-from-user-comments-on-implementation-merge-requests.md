---
id: TASK-46
title: Apply incremental work from user comments on implementation merge requests
status: To Do
assignee: []
created_date: '2026-12-23 15:00'
labels:
  - lifecycle
  - implementation
dependencies: []
references:
  - src/internal/worker/userstoryreview/mrcomment.go
  - src/internal/worker/taskimplementation/template.go
  - src/internal/worker/taskimplementation/workflow.go
  - src/internal/worker/lifecycle/state.go
  - src/internal/worker/lifecycle/machine.go
  - src/internal/provider/provider.go
  - src/internal/provider/forgejo.go
  - web/src/lifecycle/lifecycle-status.ts
  - spec/agents.md
  - spec/lifecycle.md
  - src/README.md
type: feature
ordinal: 61000
---

## Description

<!-- SECTION:DESCRIPTION:BEGIN -->
A user comment on a completed implementation MR reaches no agent. On 2026-12-23, comment 167 "Rebase onto main for this MR" was posted on `root/Odin` MR !11 ("Implement TASK-004: Handle quit signals for clean exit", lifecycle row `ready_for_review`). No workflow started: `MrCommentInputFromEvent` in `src/internal/worker/userstoryreview/mrcomment.go` only accepts comments on refinement MRs (`Refine ...`) and draft implementation MRs (`Implement (draft) ...`), and the implementation template registers no comment trigger at all. Temporal shows no `mrCommentWorkflow` for comment 167. The row is also `ready_for_review`, a terminal lifecycle state, and the provider client cannot update or rebase an MR branch.

So an operator looking at an open implementation MR cannot ask for a change: not a small follow-up, not a rebase or sync with the base branch, not even a question. The only way to get more work is another task commit or a fresh implementation run. This ticket makes the implementation MR itself conversational: a user comment on an open complete implementation MR starts an incremental implementation run on the same branch and MR, with the agent reading the task and the comment and acting on the existing work.

Draft MRs keep their existing refiner hand-off path; this ticket is about the complete MR a human reviews. Comments on merged or closed MRs, agent-authored comments, and duplicate deliveries must not start work.
<!-- SECTION:DESCRIPTION:END -->

## Acceptance Criteria
<!-- AC:BEGIN -->
- [ ] #1 A user comment on an open, complete implementation MR (title `Implement ...`, not `(draft)`) starts exactly one incremental implementation run; a duplicate delivery, the agent own response comment, and comments on merged, closed, or unrelated MRs start none
- [ ] #2 The run reads the task and its acceptance criteria, the MR base and head, the current branch contents, and the triggering comment, then makes the requested change as new commits on the existing implementation branch and updates the same MR; it never opens a second branch or merge request
- [ ] #3 A comment that asks to sync or rebase the MR with its base branch is carried out through a provider capability that updates the MR branch, implemented by both Forgejo and the fake; a conflict is reported in a reply and never force-pushed or silently dropped
- [ ] #4 A comment that only asks a question or asks for an explanation is answered on the MR with no commit
- [ ] #5 Exactly one response comment is posted per processed comment, naming what changed with its commit or why nothing changed; reprocessing the same comment is idempotent and posts no second response
- [ ] #6 The lifecycle state graph no longer treats `ready_for_review` as immutable for this path: an incremental run is recorded with its revision and commits and returns the MR to `ready_for_review` on success, while a failed run reaches a non-ready failure or hand-off state; state validation, transition tests, and the web UI progress mapping cover it
- [ ] #7 An LLM or provider failure posts a readable failure comment, leaves no duplicate commits, and does not corrupt or silently advance lifecycle state
- [ ] #8 Tests cover trigger routing for complete, draft, question-only, agent-authored, duplicate, closed, and unrelated comments; same-branch commits and same-MR updates; a rebase or sync request and its conflict case; idempotent reprocessing; lifecycle transitions; and provider failure; `go test ./...`, `go vet ./...`, web tests, lint, and build pass
- [ ] #9 src/README.md, spec/agents.md, and spec/lifecycle.md document the comment trigger, the incremental run, its lifecycle path, and how it differs from the refiner hand-off and the reviewer agent
- [ ] #10 Reprocessing the real Odin !11 comment 167 on the dev stack produces a response on MR !11 and syncs the branch if it is behind main, opening no new MR and creating no duplicate branch
<!-- AC:END -->
