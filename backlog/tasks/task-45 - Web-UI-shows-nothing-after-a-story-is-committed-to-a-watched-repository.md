---
id: TASK-45
title: Web UI shows nothing after a story is committed to a watched repository
status: Done
assignee:
  - '@opencode'
created_date: '2026-12-23 14:56'
updated_date: '2026-12-23 19:15'
labels:
  - ui
  - frontend
dependencies: []
references:
  - web/src/repositories/repository.controller.ts
  - web/views/repository.ejs
  - web/README.md
  - spec/ontology.md
  - src/internal/worker/userstoryreview/workflow.go
  - web/src/repositories/provider-backlog.service.ts
modified_files:
  - web/src/watched/watched-config.service.ts
  - web/src/repositories/provider-backlog.service.ts
  - web/src/repositories/repository.controller.ts
  - web/src/app.module.ts
  - web/views/repository.ejs
  - web/public/styles.css
  - web/src/repositories/provider-backlog.service.spec.ts
  - web/src/repositories/repository.controller.spec.ts
  - src/watched.yaml
  - web/README.md
  - spec/ontology.md
  - web/src/watched/watched-config.service.spec.ts
type: bug
ordinal: 60000
---

## Description

<!-- SECTION:DESCRIPTION:BEGIN -->
A story committed and pushed to the watched repository `root/Odin` produced no visible change in the operator web UI. On 2026-12-23, commit `b30c2d3567a2` ("Added basic TUI story", `backlog/tasks/task-1 - Add-basic-TUI-with-Odin-splash-screen.md`) landed on `main`, and the refinement agent did run: it opened MR !8 on `refine/task-1-add-basic-tui-with-odin-splash-screen-b30c2d3567a2` with four tasks (task-002 through task-005). The pipeline worked; the web UI showed none of it.

`GET /repositories/Odin` still renders `Odin idle` and `No task implementations yet`. The Requirements and Tasks tabs render reserved empty states because `RepositoryController` only reads the lifecycle `implementations` table and returns `empty-tab` for the other tabs (`web/src/repositories/repository.controller.ts`). Nothing in the UI reads the watched repository backlog (stories and merged tasks) or the open refinement merge request, so a repository that has just received and refined a story looks exactly like an idle repository with no work. That is what made the story appear ignored.
<!-- SECTION:DESCRIPTION:END -->

## Acceptance Criteria
<!-- AC:BEGIN -->
- [x] #1 The Requirements tab lists the stories committed to the watched repository default branch, identified from backlog frontmatter, with a link to each story item
- [x] #2 The Tasks tab lists refined tasks from the default branch and the tasks of an open refinement merge request for the repository, showing which merge request or branch each task comes from
- [x] #3 With the current Odin state, the repository page shows the committed TASK-1 story and the four tasks of open refinement MR !8 even though no lifecycle implementation row exists for the project
- [x] #4 A provider or read failure renders a readable page-level state for those tabs and never fails the page or leaks a token or secret
- [x] #5 Empty repositories and unwatched projects keep their explicit empty and not-found states
- [x] #6 Tests cover populated and empty Requirements and Tasks tabs, an open refinement merge request, a provider failure, and the existing tab order and unknown-tab fallback; the web suite, lint, and build pass
<!-- AC:END -->

## Implementation Plan

<!-- SECTION:PLAN:BEGIN -->
1. Add an entry(project) read to WatchedConfigService that hands the server-side provider reader a watched entry's repository URL and optional access token; page models stay display-safe.
2. Add ProviderBacklogService (web/src/repositories): resolve the Forgejo base URL, owner/name, and token from the entry URL; read the default branch, backlog/tasks listings, file contents, and open refine/* merge requests through the Forgejo REST API; parse backlog frontmatter and classify story/task exactly as src/internal/worker/backlog does (type: task = task, else story). Results are display-safe items plus ok / not-configured (entry without a usable URL) / unavailable (provider or read failure) page states; tokens and secrets never reach a result or a message, details are logged only.
3. Wire RepositoryController: the Requirements tab renders stories from the default branch; the Tasks tab renders default-branch tasks plus the tasks of open refinement MRs, each labeled with its branch or merge request. Merged/Released keep their reserved empty states; Implementation is unchanged; pages never 500.
4. Update repository.ejs and styles.css: backlog lists with tallies, per-item links, task source labels, and readable not-configured/unavailable states.
5. Record repository URLs in the dev watched config (src/watched.yaml) the way the installer records them, so dev Odin (story TASK-1 + merged tasks) and BeanieGenie (empty) exercise the tabs.
6. Update web/README.md and the spec/ontology.md repository-page table (Requirements/Tabs now provider-backed; Merged/Released stay reserved).
7. Tests: service spec against a stub Forgejo HTTP server (populated, empty, refine MR, 404, failure, auth header, classification, token never in results); controller page tests (populated/empty Requirements and Tasks, refine MR source, provider failure, not-configured, secret non-disclosure) while keeping tab-order and unknown-tab coverage.
8. Run the web suite, lint, and build; verify the page against the live dev stack.
<!-- SECTION:PLAN:END -->

## Implementation Notes

<!-- SECTION:NOTES:BEGIN -->
Design: the Requirements and Tasks tabs read the watched repository itself from its provider through a new ProviderBacklogService. Coordinates come from the watched entry's repository URL (instance base + owner/name, subpath-safe) and the entry's optional access token, exposed by a new WatchedConfigService.entry() that hands the token only to the server-side reader — the display model never gains it. Story/task classification and the refine/ prefix mirror src/internal/worker/backlog exactly. Provider failures and entries without a usable URL are readable page states; details go to the log only.

Live verification on the dev stack: /repositories/Odin?tab=requirements shows the committed TASK-1 story with its Forgejo link; ?tab=tasks shows TASK-002..005, each 'From main'. Note the Odin state moved on since the task was written: refinement MR !8 is merged, so its four tasks now sit on the default branch and show there; the open-refinement-MR path is covered by the stub-backed service and controller tests (tasks labeled '!8 · refine/…' with the MR link). Unreachable provider renders 'Backlog unavailable', entry without URL renders 'Backlog not readable', unwatched project stays 404; a scan of every rendered page found zero occurrences of the config token or webhook secret.

Dev config src/watched.yaml now records repository URLs the way the installer records them, so dev Odin and BeanieGenie exercise the tabs.

Verification: web suite 107 passed (exit 0), oxlint exit 0, nest build exit 0. New specs: provider-backlog.service.spec.ts (stub Forgejo HTTP server: populated stories/tasks, refine MR source, empty 404 listing, not-configured, provider failure, token header only, classification and stem fallback, coordinatesOf) and repository.controller.spec.ts additions (populated/empty tabs, MR source rendering, provider failure, not-configured, secrets absent); watched-config.service.spec.ts covers entry().
<!-- SECTION:NOTES:END -->

## Final Summary

<!-- SECTION:FINAL_SUMMARY:BEGIN -->
The repository page's Requirements and Tasks tabs now read the watched repository's backlog from its provider, so a committed story and its refinement are visible before any lifecycle work starts — the silent-ui bug is fixed.

A new ProviderBacklogService (web/src/repositories) resolves the Forgejo (or Gitea) instance and repository from the watched entry's repository URL, authenticates with the entry's optional access token, and reads the default branch's backlog/tasks files plus the tasks of open refine/* merge requests. Story/task classification mirrors the Go backlog package (frontmatter type: task vs anything else). WatchedConfigService gained entry(), which hands the URL and token to that server-side reader only; the display model, responses, and logs never see the token or webhook secret.

Requirements lists the default branch's stories with frontmatter id/title and a provider link; Tasks lists default-branch tasks and open-refinement-MR tasks, each labeled with its branch or merge request. Empty repositories keep their explicit empty states; entries without a usable URL render a readable not-configured state; provider or read failures render a readable unavailable state; unwatched projects stay 404; no tab read ever fails the page. Merged/Released remain reserved empty tabs.

The dev watched config now records repository URLs the way the installer does. Verified live on the dev stack: Odin's Requirements tab shows the committed TASK-1 story, its Tasks tab shows the four refined tasks (MR !8 has since been merged, so they read from the default branch; the open-refinement-MR path is covered by the stub-backed tests), failure states render readably, and no page contains the config token or secret. Web suite (107 tests), oxlint, and nest build all pass.

Risk/follow-up: the story/task classification rule is mirrored in TypeScript rather than shared with Go; if the Go rule ever changes, the web copy must follow. Backlog reads are per-page-render (N+1 provider calls per open refinement MR); fine at current scale.
<!-- SECTION:FINAL_SUMMARY:END -->
