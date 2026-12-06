---
id: TASK-35
title: Request review on a completed implementation MR with a formal comment
status: To Do
assignee: []
created_date: '2026-12-06 20:26'
labels: []
milestone: m-0
dependencies:
  - TASK-31
references:
  - src/internal/worker/taskimplementation/mr.go
  - src/internal/worker/taskimplementation/mrsubmission.go
  - src/internal/worker/taskimplementation/workflow.go
  - src/internal/provider/provider.go
  - src/internal/worker/userstoryreview/mrcomment.go
  - src/README.md
type: feature
ordinal: 47000
---

## Description

<!-- SECTION:DESCRIPTION:BEGIN -->
TASK-31 makes a completed implementation MR ready for review (the draft marker is removed and lifecycle state becomes `ready_for_review`), but nothing on the MR itself asks anyone to review it. A human has to infer readiness from the title or the lifecycle database, and there is no durable review-request event for a later reviewer agent to consume. The implementation agent should post a concise, human-readable review-request comment on the MR when the implementation is complete, naming the task and the implementation commit, so the request is visible where reviewers look. This ticket deliberately stops at the comment: it does not start, notify, or assign an autonomous reviewer agent, and it must not be wired into TASK-33 yet. The comment must not use the refiner hand-off marker or any marker that triggers an existing workflow. Partial draft MRs must never request review. Posting must be idempotent across Temporal retries and both the initial and resumed completion paths, so one ready MR carries one request for its current implementation commit.
<!-- SECTION:DESCRIPTION:END -->

## Acceptance Criteria
<!-- AC:BEGIN -->
- [ ] #1 A completed implementation posts exactly one formal review-request comment on its MR, on both the initial and resumed completion paths.
- [ ] #2 A partial/draft implementation posts no review-request comment.
- [ ] #3 The comment names the task id/title, the implementation commit, and that the MR is ready for human review; it is readable without the lifecycle database.
- [ ] #4 Posting the comment does not start, forward to, or assign an autonomous reviewer agent, and does not use a marker that triggers an existing workflow.
- [ ] #5 Posting is idempotent per MR and implementation commit: workflow or activity retries and repeated runs do not add duplicate review-request comments.
- [ ] #6 A provider failure posting the comment surfaces a clear error without changing implementation readiness or opening duplicate work.
- [ ] #7 Tests cover initial completion, resumed completion, the partial no-request case, retry idempotency, and the no-agent-trigger guarantee.
- [ ] #8 A live dev-stack run on a ready implementation MR shows the review-request comment and no reviewer-agent run.
- [ ] #9 src/README.md documents the review-request comment and its boundary from the future reviewer agent.
<!-- AC:END -->
