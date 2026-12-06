---
id: TASK-34
title: Park the implementation cycle for user input when the refiner cannot answer
status: Done
assignee:
  - '@agent'
created_date: '2026-12-06 20:23'
updated_date: '2026-12-06 20:34'
labels: []
milestone: m-0
dependencies:
  - TASK-31
references:
  - src/internal/worker/lifecycle/state.go
  - src/internal/worker/lifecycle/machine.go
  - src/internal/worker/userstoryreview/mrcomment.go
  - src/internal/worker/taskimplementation/workflow.go
  - src/README.md
type: bug
ordinal: 46000
---

## Description

<!-- SECTION:DESCRIPTION:BEGIN -->
TASK-31 closes the implementation -> refiner -> resumed implementation loop, but only for answers the refiner can produce. The lifecycle has no user-input or escalation status: `awaiting_refiner` may only move to `refiner_answer_recorded`, and the refiner records that transition only when it commits a task update. When the refiner interprets the hand-off and produces no update (or reports that it cannot answer), it posts a response but commits nothing, so no answer commit exists, no resume is triggered, and the row remains `awaiting_refiner` forever. A repeated insufficient answer can also make the agents hand the same MR back and forth with no round bound. `terminal_failure` is not a fit: that status means a non-retryable agent failure, not a request for a human answer. This leaves the promised hand-off cycle without a safe resting point when the issue is genuinely a product/user decision.
<!-- SECTION:DESCRIPTION:END -->

## Acceptance Criteria
<!-- AC:BEGIN -->
- [x] #1 A lifecycle status represents waiting for a user answer (for example `awaiting_user`) and is distinct from `awaiting_refiner` and `terminal_failure`.
- [x] #2 When the refiner cannot answer a hand-off (no update is produced or the response says it needs user input), the lifecycle moves out of `awaiting_refiner` into the user-input status instead of staying there indefinitely.
- [x] #3 A user answer on the same merge request moves the implementation out of the user-input status and resumes or refines the work without opening a duplicate MR.
- [x] #4 Repeated hand-off rounds are bounded, so an unanswered cycle parks in the user-input status (or another explicit terminal state) instead of looping forever.
- [x] #5 Tests cover refiner-cannot-answer, user-answer resume, and the round bound.
- [x] #6 src/README.md documents the hand-off cycle including the user-input resting point.
<!-- AC:END -->

## Implementation Plan

<!-- SECTION:PLAN:BEGIN -->
1. Extend the lifecycle model with a non-terminal awaiting_user status, its validations, the refiner-cannot-answer and bounded-round transitions, MaxHandOffRounds, and a Goose migration.
2. Make the refiner detect a hand-off it cannot answer (explicit needs_user_input or no task update), park the implementation in awaiting_user, and post a response asking the user for the decision.
3. Let a user answer on the same draft MR move awaiting_user back through refiner_answer_recorded and resume the implementation on the existing branch/MR.
4. In the implementation resume route, park in awaiting_user instead of starting a refiner hand-off beyond MaxHandOffRounds, updating the same MR with a user-input request.
5. Add tests for refiner-cannot-answer, user-answer resume, and the round bound.
6. Document the hand-off cycle and the user-input resting point in src/README.md.
7. Validate on the dev stack using root/BeanieGenie!22 (currently awaiting_refiner round 2).
<!-- SECTION:PLAN:END -->

## Implementation Notes

<!-- SECTION:NOTES:BEGIN -->
Lifecycle: added non-terminal awaiting_user, transitions awaiting_refiner->awaiting_user, awaiting_user->refiner_answer_recorded, implementation_resumed->awaiting_user, MaxHandOffRounds=3, adoption fallback work commit, and migration 00002 widening the status check.

Refiner: CommentInterpretation.needs_user_input plus prompt guidance; a draft implementation hand-off with needs_user_input or no task update now records awaiting_user and posts an agent-marked user-input response instead of leaving the row in awaiting_refiner. Agent comments now share backlog.AgentCommentMarker so user-input requests are not re-processed.

Resume: a still-partial resume at HandOffRound >= MaxHandOffRounds updates the same MR with a user-input request and records awaiting_user; SubmitMergeRequest gained hand_off_to_user and buildRefinerHandOff posts the user variant.

Tests: lifecycle graph/validation/park; refiner parks on no-update and explicit needs_user_input; user answer from awaiting_user records the answer; TestWorkflowResumeParksAtHandOffBound. go vet ./... and go test ./... pass.

Dev-stack verification on root/BeanieGenie!22: migration 00002 applied (goose version 2, status check includes awaiting_user). Comment 122 was processed with no usable answer -> awaiting_refiner->awaiting_user, response 123 asks for user input. Comment 124 supplied a Twilio decision -> awaiting_user->refiner_answer_recorded->implementation_resumed on the same MR; the resumed run was still partial (round 3) and the refiner could not answer hand-off 128 -> awaiting_refiner->awaiting_user (response 129). No duplicate MR; only !22 exists for the branch.
<!-- SECTION:NOTES:END -->

## Final Summary

<!-- SECTION:FINAL_SUMMARY:BEGIN -->
Added a non-terminal awaiting_user resting point to the implementation lifecycle. The refiner now detects a hand-off it cannot answer (explicit needs_user_input or no task update), parks the row in awaiting_user, and asks the user on the same MR; a user answer moves it back through refiner_answer_recorded and resumes the existing branch/MR. Repeated refiner rounds are bounded by lifecycle.MaxHandOffRounds=3, after which a still-partial resume parks for a human with a user-input request. Migration 00002 adds awaiting_user to the status constraint, and README documents the cycle. Verified with go vet, the full Go test suite, and live dev-stack runs on root/BeanieGenie!22 showing both refiner-cannot-answer parking and user-answer resume without a duplicate MR.
<!-- SECTION:FINAL_SUMMARY:END -->
