---
id: TASK-47
title: Rework the repository page around story progress
status: Done
assignee:
  - '@opencode'
created_date: '2026-12-23 19:18'
updated_date: '2026-12-23 19:47'
labels:
  - ui
  - frontend
  - backend
dependencies: []
references:
  - web/src/repositories/repository.controller.ts
  - web/src/repositories/provider-backlog.service.ts
  - web/src/lifecycle/lifecycle-status.ts
  - src/internal/worker/userstoryreview/activities.go
  - src/internal/worker/lifecycle/state.go
  - spec/ontology.md
  - web/README.md
modified_files:
  - src/internal/worker/userstoryreview/activities.go
  - src/internal/worker/userstoryreview/workflow.go
  - src/internal/worker/userstoryreview/mrcomment_activities.go
  - src/internal/worker/userstoryreview/userstoryreview_test.go
  - src/internal/worker/userstoryreview/mrcomment_test.go
  - web/src/repositories/provider-backlog.service.ts
  - web/src/lifecycle/lifecycle-status.ts
  - web/src/repositories/story-progress.ts
  - web/src/repositories/repository.controller.ts
  - web/views/partials/task-list.ejs
  - web/views/repository.ejs
  - web/public/styles.css
  - web/src/repositories/provider-backlog.service.spec.ts
  - web/src/lifecycle/lifecycle-status.spec.ts
  - web/src/navigation/navigation.spec.ts
  - web/src/repositories/story-progress.spec.ts
  - web/src/repositories/repository.controller.spec.ts
  - web/README.md
  - spec/ontology.md
type: feature
ordinal: 62000
---

## Description

<!-- SECTION:DESCRIPTION:BEGIN -->
The repository page presents its data as five disconnected tabs — Requirements, Tasks, Implementation, Merged, Released — each a flat list from its own source: stories and tasks from the provider backlog (TASK-45), implementations from the lifecycle table, and the last two still reserved. Nothing connects a story to the tasks refined from it, or those tasks to their outcome, so an operator cannot see where a story stands without cross-reading tabs and mentally joining TASK ids. The ontology names the pipeline (story → refine → tasks → implement → implementation → merged → released) but the page never walks it per story.

This task rethinks the presentation layer around story progress. Stories are the data points. Under each story appear the tasks refined from it, and each task shows its state: implementing (the implementation agent is working on it), implemented (its implementation MR is ready for review), merged (accepted into the default branch), or released (shipped in a provider release). Terminology is cleaned up in the same pass so the UI, web/README.md, and spec/ontology.md use one vocabulary.

Correlation context a future agent needs: refined task files carry no story reference today — renderTicketFile in src/internal/worker/userstoryreview/activities.go writes `dependencies: []` — and the only story↔task linkage lives in the refinement MR title/description and the `refine/*` branch name, which disappears when the MR merges. Grouping tasks per story durably therefore needs the refinement agent to record the story id on each generated task (for example in its frontmatter), plus per-task merged and released notions derived from the provider: the merge requests merged state and the repository releases, neither of which the UI reads today. The lifecycle statuses (implementation_started, awaiting_refiner, awaiting_user, refiner_answer_recorded, implementation_resumed, ready_for_review, terminal_failure; see web/src/lifecycle/lifecycle-status.ts) map onto implementing, with ready_for_review as implemented; how much detail the four top states keep (failures, awaiting-user attention) is part of the design.
<!-- SECTION:DESCRIPTION:END -->

## Acceptance Criteria
<!-- AC:BEGIN -->
- [x] #1 The repository page presents stories as the primary data points, each with the tasks refined from it grouped under it
- [x] #2 Each task under a story shows one of the states implementing, implemented, merged, or released, and a task with no implementation yet shows an explicit not-started state
- [x] #3 A story shows at-a-glance progress across its tasks, so an operator sees where it stands in the pipeline without cross-reading tabs
- [x] #4 The task-to-story link is durable in the repository data: refined tasks record the story they were refined from, so grouping survives the refinement MR merging
- [x] #5 Merged and released task states are derived from provider state (merged merge requests, releases), not from lifecycle statuses or open MRs alone
- [x] #6 One vocabulary across the UI, web/README.md, and spec/ontology.md; the stale tab model and terminology are cleaned up
- [x] #7 Existing guarantees hold: provider or database failures render readable page states, tokens and secrets never reach a page, and unwatched projects stay not-found
- [x] #8 Tests cover the story-centric view with tasks in each state, stories without refined tasks, and failure states; the web suite, lint, and build pass
<!-- AC:END -->

## Implementation Plan

<!-- SECTION:PLAN:BEGIN -->
1. **Page shape and vocabulary (decided).** Replace the five-tab page with one story-progress page at `/repositories/:project`. Remove `REPOSITORY_TABS`, `TAB_LABELS`, `normalizeTab`, `tabLinks`, and the `?tab` query from `repository.controller.ts`; the route takes only the project. UI vocabulary: **story**, **task**, and the five task states **Not started**, **Implementing**, **Implemented**, **Merged**, **Released**. Lifecycle status labels stay as secondary detail only. Change the sidebar complete badge from `N ready` to `N implemented` so the sidebar uses the same vocabulary.

2. **Durable story link (Go: `src/internal/worker/userstoryreview`).**
   - Add `StoryID string` (`json:"story_id"`) to `CommitTicketsInput`; `workflow.go` passes the already-available `content.meta.ID` on the existing `CommitTickets` call.
   - Change `renderTicketFile(id, t, storyID, now)` to write `parent_task_id: <StoryID>` inside the frontmatter (after `dependencies`) when `storyID` is non-empty; omit the key when the story carries no id. `parent_task_id` is the Backlog.md field the CLI already understands (`backlog task create -p TASK-1`), so later CLI edits preserve it.
   - Keep the link durable through the MR-comment rewrite path: `validateTicketUpdate` refuses a rewrite that changes `parent_task_id`, and `updatedTicketContent` re-inserts the original `parent_task_id` when a rewrite drops it (alongside the existing `bumpUpdatedDate` fix-up).
   - Tests: `TestRenderTicketFile` with and without a story id; a `CommitTickets` test asserting the committed frontmatter carries the parent; the workflow test asserting the activity receives the story id; MR-comment tests for changed and dropped `parent_task_id`.

3. **Provider reads (`web/src/repositories/provider-backlog.service.ts`).**
   - Parse `parent_task_id` in `parseFrontmatter`/`ParsedItem` next to `id`/`title`/`type`.
   - Replace `stories()`/`tasks()` with `overview(project)`: one default-branch pass returning stories and tasks (each with `parentId` and its source) plus open `refine/*` MR tasks as today. Keep the existing `ok` / `not-configured` / `unavailable` result union, the display-safe fields, and the token in the `Authorization` header only.
   - Add `outcomes(project, mrNumbers)`: resolve coordinates, read `GET repos/{repo}/releases` (keep published, non-draft entries with `tag_name`, `html_url`, `target_commitish`, `published_at`) and each distinct MR via `GET repos/{repo}/pulls/{number}` (`number`, `merged`, `merged_at`, `merge_commit_sha`, `base.ref`, `html_url`). A 404 MR means "not merged" (stale lifecycle row), not a page failure; any other read failure is `unavailable`.
   - Merged rule: derive only from the provider's `merged === true`, never from a lifecycle status or an open MR. Released rule: merged and a published non-draft release whose `target_commitish` equals the MR's base branch (empty target means the default branch) and whose `published_at >= merged_at`; document the assumption that releases are cut from that branch without history rewrites.
   - Tests against the stub Forgejo: parent parsing, default-branch and open-refinement tasks, release and per-MR reads, merged/released mapping, 404 MR, provider failure, token never in a result or message.

4. **Lifecycle-to-state mapping (`web/src/lifecycle/lifecycle-status.ts`).** Add one table-driven helper mapping `implementation_started`, `awaiting_refiner`, `awaiting_user`, `refiner_answer_recorded`, `implementation_resumed` to **Implementing**, `ready_for_review` to **Implemented**, and any unknown status to Implementing with an "unknown" detail; `terminal_failure` stays an implementation attempt and is surfaced as Implementing with a failure detail. Keep `cycleProgress` for the nested detail. Tests in `lifecycle-status.spec.ts`.

5. **Story join and presenter (new pure module `web/src/repositories/story-progress.ts`).**
   - Inputs: stories, tasks (with `parentId`/source), lifecycle implementations, MR outcomes, releases, default branch, now.
   - Output: stories in provider order, each with its tasks grouped by `parent_task_id`; an explicit unlinked group for tasks whose story is missing from the default branch, and a lifecycle-only group for rows whose task file no longer exists, so no work disappears.
   - Task state precedence: **Released > Merged > Implemented > Implementing > Not started**; not started means no lifecycle row. Implementing/Implemented rows carry nested lifecycle detail: status label, cycle progress, hand-off round, MR link, failure reason, and awaiting-user attention. Merged rows carry merge time/MR; released rows carry the covering release link.
   - Story progress: a count per state plus a one-line summary (for example `1 implementing · 2 merged`), and an explicit "Not refined yet" for a story whose task list is empty.
   - Tests: a task in each state, state precedence, grouping by parent, a story without tasks, unlinked and lifecycle-only rows, release coverage, failure and awaiting-user detail.

6. **Controller, view, and styles (`repository.controller.ts`, `web/views/repository.ejs`, `web/public/styles.css`).**
   - Keep membership settled by the watched config first (`config-error`, `not-found` unchanged). Then read summaries, `overview`, implementations, and `outcomes`; any provider or database failure renders one readable page-level unavailable state, the not-configured case keeps its own message, and no page ever 500s. The model stays display-safe; the token and webhook secret never enter it.
   - Render a page header, overall task-state tallies, then one section per story with its task rows and state badges; after the stories, the unlinked and lifecycle-only sections with a short explanation. Keep file/MR/release links.
   - Remove unused `.tabs`/`.tab`/`.backlog` styles; add compact story/task/state-badge styles.
   - Rewrite the controller page tests around the story view: tasks in every state, a story without refined tasks, unlinked/lifecycle-only groups, provider failure, database failure, not-configured, not-found, and secrets absent; delete the tab-order and unknown-tab tests.

7. **Documentation.** Rewrite the repository-page section of `web/README.md` for the single story view (state meanings, `parent_task_id` link, merged/release derivation) and update `spec/ontology.md` (repository-page section and vocabulary; keep "requirement" only as an alias of story).

8. **Verification.** `cd web && npm test && npm run lint && npm run build`; in `src`, `go test ./...` and `go vet ./...`; optionally spot-check `/repositories/Odin` on the dev stack.
<!-- SECTION:PLAN:END -->

## Implementation Notes

<!-- SECTION:NOTES:BEGIN -->
Implemented the story-centric repository page.

Go (src/internal/worker/userstoryreview):
- CommitTicketsInput carries StoryID; the workflow passes the story's frontmatter id; renderTicketFile writes parent_task_id (omitted when the story has no id).
- Refinement-comment rewrites cannot change parent_task_id; a dropped link is restored from the original (ensureParentTaskID). The mrcomment test ticket helper passes an empty story id.
- Tests: render with/without story id, CommitTickets committed frontmatter, workflow end-to-end link, dropped/changed/added parent in updatedTicketContent.

Web:
- ProviderBacklogService now exposes overview(project) (default branch, stories, parent-linked default-branch and refine/* MR tasks) and outcomes(project, mrNumbers) (releases plus per-MR merged/base/merge time; 404 means not merged; released = merged plus earliest published non-draft release targeting the MR base at or after the merge; newest release page only).
- lifecycle-status maps every lifecycle status to Implementing/Implemented and exposes the five task-state labels; sidebar complete badge now reads 'N implemented'.
- New pure story-progress module joins stories, tasks (parent_task_id), lifecycle rows, and provider outcomes; precedence Released > Merged > Implemented > Implementing > Not started; unlinked and lifecycle-only groups keep every row visible; story summaries and per-state counts.
- Controller renders one page state at a time (config-error, not-found, not-configured, unavailable, ok); view and styles replaced the five-tab model with story sections, task rows, state badges; removed tab/impl/backlog CSS.
- Docs: web/README.md and spec/ontology.md rewritten for the story vocabulary and merged/released derivation.

Verification: cd web && npm test (119 passed, 3 skipped), npm run lint, npm run build; cd src && go test ./... and go vet ./... all pass.
<!-- SECTION:NOTES:END -->

## Final Summary

<!-- SECTION:FINAL_SUMMARY:BEGIN -->
The repository page is now one story-progress page.

What changed:
- Refined tasks record their story durably as parent_task_id; the refinement workflow passes the story id, and the MR-comment rewrite path cannot change or drop it.
- The page reads the default branch once (stories, parent-linked tasks, open refine/* proposals), each implementation MR's provider state, and the repository's releases. Merged comes only from the provider's merged flag; released requires a published non-draft release cut from the MR's base branch after the merge.
- A pure story-progress join groups tasks under their story, assigns Not started / Implementing / Implemented / Merged / Released with that precedence, keeps unlinked tasks and lifecycle-only rows in their own groups, and gives each story a summary plus per-state counts.
- The five tabs and their query parameter, view, CSS, and vocabulary are gone; sidebar badges say 'N implemented'; web/README.md and spec/ontology.md document the one vocabulary.

Verification: web npm test 119 passed / 3 skipped, npm run lint clean, npm run build ok; src go test ./... and go vet ./... pass.

Risks: release coverage assumes releases are cut from the target branch without history rewrites and reads only the newest 50 releases, so an older merge shows as merged. Tasks refined before this change carry no parent and appear under Tasks without a story. Merged/released derivation needs a lifecycle row with an MR number (rows are never deleted).
<!-- SECTION:FINAL_SUMMARY:END -->
