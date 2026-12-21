---
id: TASK-38
title: >-
  Start one implementation workflow per task when a commit touches multiple
  tasks
status: To Do
assignee: []
created_date: '2026-12-07 11:03'
updated_date: '2026-12-07 11:04'
labels:
  - temporal
  - implementation
dependencies: []
references:
  - src/internal/worker/taskimplementation/template.go
  - src/internal/worker/taskimplementation/workflow.go
  - src/internal/worker/backlog
  - scripts/commit-sample-story.sh
type: bug
ordinal: 53000
---

## Description

<!-- SECTION:DESCRIPTION:BEGIN -->
When a single commit to `main` adds multiple backlog task files, the listener starts a single `taskImplementationWorkflow` execution whose input carries every classified task path. `TaskImplementationWorkflow` then loops over `Input.TaskPaths` inside one execution and implements all of them in sequence, so one Temporal run owns several independent task implementations.

That conflates tasks that should be independently observable, retryable, and recoverable. One slow or failing task blocks or fails the run for the others, the Temporal history/status cannot answer "what happened to task X", and the intended model — one implementation workflow per task, as TASK-19/TASK-20 describe for the trigger path — is not what actually happens for multi-task commits.

The routing trigger (`routeFromClassification` in `src/internal/worker/taskimplementation/template.go`) already receives the classified `TaskPaths`; it currently returns one workflow input containing all of them. The desired behavior is one workflow execution per task path, each carrying exactly one task path and otherwise the same commit context, leaving single-task commits byte-for-byte equivalent to today.

Discovered while exercising the implementation flow with commits that add several tasks at once; no existing ticket tracks multi-task workflow fan-out.

**Reproduction:** run `just commit-sample-story`. Its refinement merge request lands several task files in `main` in one merge commit, and that commit starts a single `taskImplementationWorkflow` instead of one workflow per task.
<!-- SECTION:DESCRIPTION:END -->

## Acceptance Criteria
<!-- AC:BEGIN -->
- [ ] #1 A commit that adds or modifies N backlog task files starts exactly N taskImplementationWorkflow executions
- [ ] #2 Each started execution carries exactly one task path, with the same repository, branch, SHA, and commit context as the triggering commit
- [ ] #3 Each task workflow execution creates its own implementation branch, merge request, and lifecycle state, and a failure in one does not fail or block the others
- [ ] #4 A commit with a single task still starts exactly one execution with unchanged input and behavior
- [ ] #5 A mixed commit still routes only its task files to implementation and its user stories to userStoryReviewWorkflow; the refiner-answer resume path is unchanged
- [ ] #6 Tests cover a multi-task commit starting one workflow per task and assert the per-execution input contains a single task path
<!-- AC:END -->
