---
id: TASK-28
title: >-
  Fix MR comment updates when the LLM prefixes ticket content with a path
  heading
status: Done
assignee:
  - '@opencode'
created_date: '2026-12-05 09:10'
updated_date: '2026-12-05 09:19'
labels: []
dependencies: []
references:
  - src/internal/worker/userstoryreview/mrcomment_activities.go
  - src/internal/worker/userstoryreview/mrcomment.go
modified_files:
  - src/internal/worker/userstoryreview/mrcomment_activities.go
  - src/internal/worker/userstoryreview/mrcomment.go
  - src/internal/worker/userstoryreview/mrcomment_test.go
priority: high
type: bug
ordinal: 31000
---

## Description

<!-- SECTION:DESCRIPTION:BEGIN -->
A comment on refinement MR !2 (`root/Odin`) asked for splash-screen alignment and logging changes. `interpretComment` returned two ticket updates whose `content` began with a Markdown heading copied from the ticket-listing prompt:

```markdown
### backlog/tasks/task-004 - Implement splash screen view function

---
id: TASK-004
...
```

`updatedTicketContent` requires the content to start with the YAML frontmatter (`frontmatterBlock` trims only whitespace, then checks the first line is `---`), so `applyTicketUpdates` failed with `updated ticket lost the frontmatter block`. The activity exhausted all 5 attempts and `mrCommentProcessorWorkflow` failed, leaving the user comment unanswered.

The invalid interpretation is produced once and frozen in workflow history; every activity retry receives the same `updates` input, so retries can never succeed. This is deterministic model-output validation, not a transient provider error.

Evidence: Temporal workflow `mrCommentProcessorWorkflow-forgejo|root/Odin|mr|2`, run `01a24573-e573-7c0e-92c0-b4905c982e78`; `applyTicketUpdates` scheduled at event 23 with both updates carrying the heading; activity failed at event 25 with `RETRY_STATE_MAXIMUM_ATTEMPTS_REACHED`; workflow failed at event 29.
<!-- SECTION:DESCRIPTION:END -->

## Acceptance Criteria
<!-- AC:BEGIN -->
- [x] #1 A ticket update whose content has a leading `### <path>` heading before the frontmatter is handled: either normalized to the frontmatter-first form or rejected by re-running comment interpretation with the validation error, not by retrying the same activity input
- [x] #2 Deterministic ticket-content validation failures cannot exhaust `applyTicketUpdates` retries: the failure is non-retryable and routed back to interpretation, or the content is validated/normalized before the activity is scheduled
- [x] #3 When ticket updates cannot be applied, the workflow still posts a response on the MR explaining the failure instead of leaving the comment unanswered
- [x] #4 Tests cover ticket content wrapped in a leading path heading and the retry/re-interpretation behavior; a workflow test proves a validation failure does not cause five futile activity attempts
- [x] #5 Reprocessing comment 79 on `root/Odin` MR !2 succeeds and commits the intended task-004 and task-006 updates
<!-- AC:END -->

## Implementation Plan

<!-- SECTION:PLAN:BEGIN -->
1. Normalize a leading Markdown path heading off LLM ticket-update content before frontmatter validation, in the workflow's validatedUpdates and the activity's updatedTicketContent.
2. Split ticket content validation (frontmatter + id) out of updatedTicketContent so it can run deterministically in the workflow before ApplyTicketUpdates is scheduled.
3. Re-run comment interpretation with the validation error when content validation fails (bounded attempts); mark the final failure non-retryable at the activity boundary.
4. On validation exhaustion or ApplyTicketUpdates failure, post a failure response comment that references the comment id, so the MR is never left unanswered.
5. Add unit + workflow tests: leading-heading normalization, re-interpretation after a bad first response, no futile apply attempts, and failure response text.
<!-- SECTION:PLAN:END -->

## Implementation Notes

<!-- SECTION:NOTES:BEGIN -->
Implemented leading path-heading normalization, pre-scheduling frontmatter/id validation, bounded re-interpretation with the validation error, non-retryable apply validation errors, and failure response comments. All Go tests and vet pass. Reprocessed live comment 79 on root/Odin MR !2 via Temporal reset with the new worker build: workflow completed, commit 15f75f117fbb updated task-004, task-005, and task-006, and response comment 80 was posted.
<!-- SECTION:NOTES:END -->

## Final Summary

<!-- SECTION:FINAL_SUMMARY:BEGIN -->
Ticket updates are now robust to the model copying the prompt's '### <path>' listing heading into ticket content.

Changes:
- normalizeTicketContent strips leading Markdown listing headings before frontmatter validation, in both the workflow validation and updatedTicketContent.
- validatedUpdates validates each update's frontmatter and id against the ticket's current content before ApplyTicketUpdates is scheduled, so deterministic content errors never reach the activity's retry policy.
- A content validation failure re-runs comment interpretation once with the validation error fed back to the model; the activity's own content validation failures are non-retryable.
- If validation still fails, or ApplyTicketUpdates fails, the workflow posts a failure response referencing the comment id before failing the run, so the MR is never left unanswered.
<!-- SECTION:FINAL_SUMMARY:END -->
