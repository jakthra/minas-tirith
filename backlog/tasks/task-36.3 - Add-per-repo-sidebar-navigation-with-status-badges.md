---
id: TASK-36.3
title: Add per-repo sidebar navigation with status badges
status: Done
assignee:
  - '@jakobt'
created_date: '2026-12-07 10:48'
updated_date: '2026-12-07 10:53'
labels:
  - ui
  - frontend
dependencies:
  - TASK-36.2
references:
  - web/views/partials/header.ejs
  - web/views/watched.ejs
  - web/public/styles.css
  - web/public/tokens.css
  - web/src/watched/watched.controller.ts
modified_files:
  - web/src/navigation/navigation.ts
  - web/src/navigation/navigation.spec.ts
  - web/src/repositories/repository.controller.ts
  - web/src/watched/watched.controller.ts
  - web/views/partials/header.ejs
  - web/views/watched.ejs
  - web/public/styles.css
  - web/src/watched/watched.controller.spec.ts
  - web/src/repositories/repository.controller.spec.ts
  - web/README.md
parent_task_id: TASK-36
type: feature
ordinal: 51000
---

## Description

<!-- SECTION:DESCRIPTION:BEGIN -->
The originating ask of this initiative: watched repos in the navbar. Today the sidebar holds one link, "Watched repositories". Operators should see, on every page, each watched repository with an at-a-glance badge of its work state, and reach that repository's detail page in one click. The watched-list rows should link to the same pages and carry the same aggregates.

Navigation membership comes from the watched config — the source of truth for what is watched — with state badges as an additive layer: when the database is down, the nav still lists every repo with neutral badges. Styling follows the existing design tokens; no client-side JavaScript.
<!-- SECTION:DESCRIPTION:END -->

## Acceptance Criteria
<!-- AC:BEGIN -->
- [x] #1 The sidebar lists every watched repository as a link to its detail page, with the current repository's item highlighted when active
- [x] #2 Each sidebar item shows a badge distinguishing work that needs attention (awaiting_user, terminal_failure) from active work and from idle or complete repositories
- [x] #3 The watched-list rows link to their repository pages and show the same per-repo aggregates (status counts, last activity)
- [x] #4 When Postgres is unreachable, navigation and the watched list still render every watched repository with neutral state
- [x] #5 Badge and status styles are built on the existing CSS token system, consistent with the current design; no client-side JavaScript is added
- [x] #6 Tests cover the navigation data on both pages, badge rendering for attention/active/idle, and the database-down degradation
<!-- AC:END -->

## Implementation Plan

<!-- SECTION:PLAN:BEGIN -->
1. Derive sidebar data from the watched config (source of truth) plus lifecycle summaries: every watched project is a link, with a text badge for attention, active, complete, or idle. Unavailable state keeps every project with a neutral badge.
2. Render the same repositories and aggregates in the watched list row, linking each to its detail page.
3. Highlight the current repository in the sidebar via activeRepository; keep the existing Watched repositories link active on the list page.
4. Extend the Furrow token system (paper sidebar, tangerine active link, small sentence-case badge text) without client-side JavaScript.
5. Test navigation data on both pages, badge tones for attention/active/complete/idle, active highlighting, and database-down degradation.
<!-- SECTION:PLAN:END -->

## Implementation Notes

<!-- SECTION:NOTES:BEGIN -->
Added buildNavigation, which derives the sidebar from the watched config and lifecycle summaries. Every watched repository links to its detail page with a text badge (attention, active, complete, idle) and the current repository is highlighted with aria-current. The watched list rows now link to the same pages and show the same per-status counts and last activity. A database outage keeps every repository with a neutral state-unavailable badge. Styling extends Furrow tokens with no client-side JavaScript; Hallmark sloplint reports 0 FAIL.
<!-- SECTION:NOTES:END -->

## Final Summary

<!-- SECTION:FINAL_SUMMARY:BEGIN -->
Watched repositories now appear in the sidebar on every page as links to their detail pages, each with an at-a-glance badge: attention (awaiting_user/terminal_failure), active, ready, or idle. The watched list rows link to the same pages and show per-status counts and relative last activity. The current repository is highlighted and marked aria-current. When Postgres is unreachable every repository still renders with a neutral state-unavailable badge. Verified with 40 passing web tests covering navigation data on both pages, attention/active/complete/idle tones, active highlighting, and database-down rendering, plus npm run build/lint and a clean Hallmark sloplint.
<!-- SECTION:FINAL_SUMMARY:END -->
