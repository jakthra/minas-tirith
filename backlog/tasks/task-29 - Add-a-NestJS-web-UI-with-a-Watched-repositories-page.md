---
id: TASK-29
title: Add a NestJS web UI with a Watched repositories page
status: Done
assignee:
  - '@opencode'
created_date: '2026-12-05 09:24'
updated_date: '2026-12-06 21:23'
labels:
  - ui
  - nestjs
  - frontend
dependencies: []
references:
  - src/internal/configstore/file.go
  - src/watched.yaml
modified_files:
  - .gitignore
  - .hallmark/log.json
  - .hallmark/preflight.json
  - justfile
  - src/README.md
  - web/.gitattributes
  - web/.oxlintrc.json
  - web/.prettierrc
  - web/README.md
  - web/nest-cli.json
  - web/package.json
  - web/package-lock.json
  - web/public/base.css
  - web/public/styles.css
  - web/public/tokens.css
  - web/src/app.module.ts
  - web/src/app.setup.ts
  - web/src/config.ts
  - web/src/main.ts
  - web/src/watched/watched-config.service.ts
  - web/src/watched/watched-config.service.spec.ts
  - web/src/watched/watched.controller.ts
  - web/src/watched/watched.controller.spec.ts
  - web/tsconfig.build.json
  - web/tsconfig.json
  - web/views/partials/footer.ejs
  - web/views/partials/header.ejs
  - web/views/watched.ejs
  - web/vitest.config.ts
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
- [x] #1 A NestJS app exists that starts with a documented local command and serves a web page.
- [x] #2 The layout has a persistent left-hand navbar with a single "Watched repositories" item, and that page is reachable at the default route.
- [x] #3 The page lists each watched repository from the configured watched-repositories file, showing at least the project name, and handles an empty config gracefully.
- [x] #4 Webhook secrets and access tokens are never rendered in the page or any response.
- [x] #5 Automated tests cover the page and config reading, and the documented test command passes.
<!-- AC:END -->

## Implementation Plan

<!-- SECTION:PLAN:BEGIN -->
1. Scaffold a standalone NestJS app in web/ that serves server-rendered pages (no SPA build), with a shared left-hand navbar layout and a Watched repositories page at /.
2. Add a watched-config reader that parses the same YAML shape as src/internal/configstore/file.go (WATCHED_CONFIG, default ../src/watched.yaml), exposes only project names, and surfaces empty/missing/unparsable config as page states instead of crashing.
3. Render the watched repositories page with safe HTML escaping, and add Jest/Supertest tests proving the page content, empty/error states, and absence of secrets/tokens.
4. Document local run and test commands in README and justfile; run the web and Go test suites.
<!-- SECTION:PLAN:END -->

## Implementation Notes

<!-- SECTION:NOTES:BEGIN -->
Implemented the NestJS web UI in web/: a server-rendered Watched repositories page at /, a left-hand navbar layout, a config reader for the listener's watched-repositories YAML/JSON (project names only), and empty/error page states. Added 11 Vitest tests covering config parsing, page states, HTML escaping, and secret/token non-disclosure; documented npm/just run and test commands.

Verification: cd web && npm test (11 tests passed), npm run build passed, npm run lint passed, and cd src && go test ./... passed. Ran the built app against the real src/watched.yaml and confirmed GET / lists BeanieGenie and Odin while no secret or token value appears in the response.

Follow-up at the user's request: applied the Furrow theme to the web UI. Added web/public/tokens.css and web/public/base.css, rebuilt styles.css around the ruled watched register, updated the templates, and hardened parse errors so js-yaml's source snippet cannot leak secrets or tokens. Verification: 13 web tests pass, npm run build and npm run lint pass, Go tests pass, sloplint static tier is clean (0 FAIL, 0 REFLEX). The render tier did not run because puppeteer-core and Chrome are unavailable on this machine.
<!-- SECTION:NOTES:END -->

## Final Summary

<!-- SECTION:FINAL_SUMMARY:BEGIN -->
Added a standalone NestJS app under web/ that serves the operator UI as server-rendered EJS through @nestjs/platform-express. GET / renders the Watched repositories page behind a persistent left-hand navbar. WatchedConfigService reads WATCHED_CONFIG or falls back to ../src/watched.yaml, parses the listener's YAML/JSON config shape, mirrors its required project/secret/duplicate validation, and exposes only project names; empty, missing, unparsable, and invalid configs render empty/error states instead of crashing. Added 11 Vitest/Supertest tests covering config reading, page states, HTML escaping, and secret/token non-disclosure. Documented npm and just run/test commands in web/README.md, src/README.md, and justfile. Verification: npm test, npm run build, npm run lint, and go test ./... pass; the built app rendered src/watched.yaml without exposing secrets or tokens. Follow-up: groma's configured Go scanner does not cover the new web/ TypeScript app, so the architecture map does not include the web container yet.
<!-- SECTION:FINAL_SUMMARY:END -->
