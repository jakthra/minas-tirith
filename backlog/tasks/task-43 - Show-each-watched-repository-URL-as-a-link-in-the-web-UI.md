---
id: TASK-43
title: Show each watched repository URL as a link in the web UI
status: Done
assignee:
  - '@jakobthrane'
created_date: '2026-12-21 16:50'
updated_date: '2026-12-23 14:28'
labels: []
dependencies: []
references:
  - src/internal/configstore/file.go
  - web/src/watched
  - spec/system.md
  - src/internal/configstore/store.go
  - src/internal/installer/onboard.go
  - web/src/watched/watched-config.service.ts
  - web/src/watched/watched.controller.ts
  - web/views/watched.ejs
modified_files:
  - src/internal/configstore/store.go
  - src/internal/configstore/file.go
  - src/internal/installer/onboard.go
  - web/src/watched/watched-config.service.ts
  - web/src/watched/watched.controller.ts
  - web/views/watched.ejs
  - web/public/styles.css
  - src/internal/configstore/file_test.go
  - src/internal/installer/onboard_test.go
  - web/src/watched/watched-config.service.spec.ts
  - web/src/watched/watched.controller.spec.ts
type: feature
ordinal: 58000
---

## Description

<!-- SECTION:DESCRIPTION:BEGIN -->
The watched-repositories config records a project name, webhook secret, and optional access token, and the web UI lists only the project name. Operators reading the page cannot jump to the actual repository on Forgejo without reconstructing the URL by hand. This task makes the repository URL part of the watched-repository entry and renders it as a link in the UI, including for repositories that were added before the field existed.
<!-- SECTION:DESCRIPTION:END -->

## Acceptance Criteria
<!-- AC:BEGIN -->
- [x] #1 The watched-repositories config store accepts and preserves an optional repository URL (or the provider/owner/name needed to derive it) alongside the project, secret, and token
- [ ] #2 The installer and the web UI add flow record the repository URL for newly added repositories
- [x] #3 The Watched repositories page renders each repository with a link to its URL when the entry provides one
- [x] #4 Entries without a repository URL still render without a broken or empty link, and the page explains how the URL can be added
- [x] #5 Secrets and tokens remain absent from the page, responses, and logs
- [x] #6 Automated tests cover config parsing with and without the URL, link rendering, missing-URL fallback, and secret non-disclosure
<!-- AC:END -->

## Implementation Plan

<!-- SECTION:PLAN:BEGIN -->
1. Add optional URL to the configstore Repository/fileEntry, validate absolute http(s) URLs, and preserve the field on load and AddOrUpdate; cover with tests.
2. Derive the repository URL from the provider base URL and owner/name in the installer and record it on the config entry; extend onboard tests.
3. Expose the URL from the web config service without secrets, pass it through the watched controller, render an external link per repository, and explain missing URLs; update view/CSS and add page/service tests.
4. Run Go and web test suites.
<!-- SECTION:PLAN:END -->

## Implementation Notes

<!-- SECTION:NOTES:BEGIN -->
Implemented the optional repository URL end to end. The config store now carries an optional `url` per entry (validated as an absolute http(s) URL), the installer derives it from ForgejoURL + owner/name and records it, and the watched page renders it as an external link. Entries without a URL render without a link and the page explains how to add one; secrets and tokens remain outside the display model.

AC #2's web-UI half is not applicable yet: the web UI has no add flow (tracked by TASK-42). When that flow reuses the installer's Onboard path, it inherits URL recording automatically.

Verification: `go test ./...` (src), `npm test`, `npm run build`, and `npm run lint` (web) all pass. New tests cover URL parsing with and without the field, http(s) validation, installer URL derivation/persistence, link rendering, the missing-URL fallback, and secret non-disclosure.
<!-- SECTION:NOTES:END -->

## Final Summary

<!-- SECTION:FINAL_SUMMARY:BEGIN -->
Watched-repository entries can now carry an optional provider URL. The configstore reads, validates (absolute http(s)), and preserves it; the installer records ForgejoURL + owner/name automatically; the web config service exposes only project and URL, and the Watched repositories page links each repository out to that URL. Repositories without a URL render cleanly and the page explains how to add one. Secrets and tokens stay out of the page model, responses, and tests assert this.

AC #2's web-UI add-flow half is deferred: no web add flow exists yet (TASK-42); the installer half is implemented and tested, and a future flow using Onboard inherits the URL.

Verified with Go tests, web vitest suite, nest build, and oxlint.
<!-- SECTION:FINAL_SUMMARY:END -->
