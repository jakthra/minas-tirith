---
id: TASK-36
title: Show per-repo work state in the operator web UI
status: Done
assignee:
  - '@jakobt'
created_date: '2026-12-07 10:48'
updated_date: '2026-12-07 10:53'
labels:
  - ui
  - frontend
dependencies: []
references:
  - spec/lifecycle.md
  - src/internal/worker/lifecycle
  - web/src/watched
  - web/views
  - src/watched.yaml
modified_files:
  - web/src/config.ts
  - web/src/lifecycle/lifecycle-status.ts
  - web/src/lifecycle/lifecycle-pool.ts
  - web/src/lifecycle/lifecycle-state.service.ts
  - web/src/app.module.ts
  - web/src/lifecycle/lifecycle-state.service.spec.ts
  - web/src/lifecycle/lifecycle-status.spec.ts
  - web/package.json
  - web/package-lock.json
  - justfile
  - web/README.md
  - web/src/repositories/repository.controller.ts
  - web/views/repository.ejs
  - web/src/repositories/repository.controller.spec.ts
  - web/src/navigation/navigation.ts
  - web/src/navigation/navigation.spec.ts
  - web/src/watched/watched.controller.ts
  - web/views/partials/header.ejs
  - web/views/watched.ejs
  - web/public/styles.css
  - web/src/watched/watched.controller.spec.ts
type: feature
ordinal: 48000
---

## Description

<!-- SECTION:DESCRIPTION:BEGIN -->
The operator web UI (web/) shows only which repositories are watched: a list of project names read from the watched-repositories config. Everything the agents actually do in those repositories is invisible — the authoritative work state, one lifecycle State row per task implementation in Postgres (src/internal/worker/lifecycle), is reachable today only through psql or the Temporal UI. An operator cannot answer "what is being worked on in BeanieGenie right now, and does anything need my attention?" without leaving the browser.

This initiative surfaces that state in the existing server-rendered NestJS UI, per watched repository. Settled in discussion:

- Data path: the web app reads Postgres directly, read-only — the same shape as the existing watched-config boundary, where the web app already reaches a Go-owned artifact (a file path; here a DSN). A listener read API and Temporal visibility were considered and rejected: visibility is eventual and lacks merge-request and failure detail, and the listener stays a pure webhook receiver.
- Navigation: the sidebar lists each watched repo with an at-a-glance status badge — the "watched repos in the navbar" ask — and the watched-list rows link to per-repo detail pages.
- Scope: task-implementation lifecycle state only. Story-review workflows, webhook event history, and Temporal run listings are out of scope for now.

The watched config stays the source of truth for which repositories exist; Postgres state is additive, and every page must still render when the database is unreachable.

Naming context implementers need: the watched config's project field (for example BeanieGenie) is the webhook route segment, while lifecycle rows store the provider's full repository name (for example root/BeanieGenie); the two do not match literally.
<!-- SECTION:DESCRIPTION:END -->

## Acceptance Criteria
<!-- AC:BEGIN -->
- [x] #1 Every watched repository is reachable from the sidebar with an at-a-glance status badge, on every page
- [x] #2 A per-repo page lists that repository's task implementations with enough state to act on: status, task id, merge-request link, last update, failure reason
- [x] #3 States that need operator attention (awaiting_user, terminal_failure) are visually distinct from active work and completed work
- [x] #4 All pages degrade gracefully when Postgres is unreachable: watched-config-driven content still renders with a state-unavailable note, and no page returns a server error
- [x] #5 No webhook secrets or access tokens are ever rendered; the display-safe boundary of the watched config service is preserved
<!-- AC:END -->

## Final Summary

<!-- SECTION:FINAL_SUMMARY:BEGIN -->
The operator UI now surfaces per-repository lifecycle work state. A read-only pg data path (POSTGRES_DSN, dev default matching the compose stack) reads only display-safe columns from the worker's implementations table and maps provider full names (root/BeanieGenie) to watched route projects (BeanieGenie). The sidebar lists every watched repository on every page with a text badge for attention/active/ready/idle and links to /repositories/:project; the current repository is highlighted. The per-repo page lists implementations newest first with task id, branch, status, merge-request link, hand-off round, relative update time, and terminal failure reason, plus a per-status summary and explicit empty, not-watched, config-error, and unavailable states. Watched-list rows link to the same pages and show the same aggregates. All database failures become an unavailable page state, so pages render with Postgres down and no secrets/tokens leave the watched-config boundary. Verified with 40 passing web tests, npm run build/lint, and a clean Hallmark sloplint (0 FAIL) applying the existing Furrow design language.
<!-- SECTION:FINAL_SUMMARY:END -->
