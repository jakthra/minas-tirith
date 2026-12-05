---
id: TASK-29
title: Add a NestJS web UI with a Watched repositories page
status: To Do
assignee: []
created_date: '2026-12-05 09:24'
labels:
  - ui
  - nestjs
  - frontend
dependencies: []
references:
  - src/internal/configstore/file.go
  - src/watched.yaml
type: feature
ordinal: 32000
---

## Description

<!-- SECTION:DESCRIPTION:BEGIN -->
Minas Tirith is controlled today through config files and CLIs: watched repositories live in a declarative config file, and onboarding happens through the installer. There is no single place to see what the listener is watching. A small web UI gives operators a first, simple control surface and a base for future management screens.

This task adds a minimal NestJS application that serves server-rendered pages. It shows a persistent left-hand navigation bar and, for now, exactly one page: Watched repositories. The page lists the repositories read from the same watched-repositories config the listener uses; the list is read-only for this ticket. NestJS should serve the HTML directly (no separate SPA build) and expose the page at the default route. Empty or unreadable config should produce a clear page state rather than a crash. Secrets and tokens from the config must never be displayed. The local run command should be documented, and the test suite should stay green.

Out of scope: authentication and authorization, adding/editing/removing repositories, any pages beyond Watched repositories, and replacing the listener, worker, or installer.
<!-- SECTION:DESCRIPTION:END -->

## Acceptance Criteria
<!-- AC:BEGIN -->
- [ ] #1 A NestJS app exists that starts with a documented local command and serves a web page.
- [ ] #2 The layout has a persistent left-hand navbar with a single "Watched repositories" item, and that page is reachable at the default route.
- [ ] #3 The page lists each watched repository from the configured watched-repositories file, showing at least the project name, and handles an empty config gracefully.
- [ ] #4 Webhook secrets and access tokens are never rendered in the page or any response.
- [ ] #5 Automated tests cover the page and config reading, and the documented test command passes.
<!-- AC:END -->
