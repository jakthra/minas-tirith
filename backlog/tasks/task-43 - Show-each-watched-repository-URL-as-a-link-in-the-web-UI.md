---
id: TASK-43
title: Show each watched repository URL as a link in the web UI
status: To Do
assignee: []
created_date: '2026-12-21 16:50'
labels: []
dependencies: []
references:
  - src/internal/configstore/file.go
  - web/src/watched
  - spec/system.md
type: feature
ordinal: 58000
---

## Description

<!-- SECTION:DESCRIPTION:BEGIN -->
The watched-repositories config records a project name, webhook secret, and optional access token, and the web UI lists only the project name. Operators reading the page cannot jump to the actual repository on Forgejo without reconstructing the URL by hand. This task makes the repository URL part of the watched-repository entry and renders it as a link in the UI, including for repositories that were added before the field existed.
<!-- SECTION:DESCRIPTION:END -->

## Acceptance Criteria
<!-- AC:BEGIN -->
- [ ] #1 The watched-repositories config store accepts and preserves an optional repository URL (or the provider/owner/name needed to derive it) alongside the project, secret, and token
- [ ] #2 The installer and the web UI add flow record the repository URL for newly added repositories
- [ ] #3 The Watched repositories page renders each repository with a link to its URL when the entry provides one
- [ ] #4 Entries without a repository URL still render without a broken or empty link, and the page explains how the URL can be added
- [ ] #5 Secrets and tokens remain absent from the page, responses, and logs
- [ ] #6 Automated tests cover config parsing with and without the URL, link rendering, missing-URL fallback, and secret non-disclosure
<!-- AC:END -->
