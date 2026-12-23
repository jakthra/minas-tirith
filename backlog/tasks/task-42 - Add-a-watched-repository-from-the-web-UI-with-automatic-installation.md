---
id: TASK-42
title: Add a watched repository from the web UI with automatic installation
status: Done
assignee:
  - '@jakobt'
created_date: '2026-12-21 16:50'
updated_date: '2026-12-23 14:43'
labels: []
dependencies: []
references:
  - spec/system.md
  - src/internal/installer
  - src/internal/configstore/file.go
  - web/src/watched
modified_files:
  - src/internal/installer/installer.go
  - src/internal/installer/onboard.go
  - src/internal/installer/onboard_test.go
  - src/internal/installer/installer_test.go
  - src/cmd/onboard/main.go
  - src/cmd/onboard/main_test.go
  - justfile
  - .gitignore
  - web/src/config.ts
  - web/src/watched/repository-form.ts
  - web/src/watched/onboard-runner.ts
  - web/src/watched/onboarding.service.ts
  - web/src/watched/watched.controller.ts
  - web/src/app.module.ts
  - web/views/watched.ejs
  - web/public/styles.css
  - web/src/watched/repository-form.spec.ts
  - web/src/watched/onboarding.service.spec.ts
  - web/src/watched/onboard-runner.spec.ts
  - web/src/watched/watched.controller.spec.ts
  - web/README.md
  - spec/system.md
type: feature
ordinal: 57000
---

## Description

<!-- SECTION:DESCRIPTION:BEGIN -->
Watching a repository still requires running cmd/install from a terminal: the operator answers prompts and the installer creates the provider webhook and writes the watched-repositories config. The operator web UI can only list what is already watched, so adding a repository means leaving the UI, remembering the CLI flow, and restarting services afterward. This task adds an add-repository flow to the web UI that performs the whole installation automatically on submit.
<!-- SECTION:DESCRIPTION:END -->

## Acceptance Criteria
<!-- AC:BEGIN -->
- [x] #1 The Watched repositories page offers an add-repository flow that collects the provider, repository owner/name or URL, Forgejo base URL, and a per-repository access token with the token masked in the form
- [x] #2 Submitting the flow automatically generates a webhook secret, creates the provider webhook targeting the listener endpoint, and writes the watched-repositories config entry, reusing the existing installer/provider onboarding behavior instead of duplicating it
- [x] #3 A successful add makes the repository appear in the watched list without any manual file edit or separate CLI run
- [x] #4 A failed webhook creation or config write leaves the existing config unchanged and reports a readable error in the UI
- [x] #5 Repository secrets and access tokens are never rendered in a page, response, or log
- [x] #6 Re-adding an already watched repository produces a clear result without creating a duplicate config entry or webhook
- [x] #7 Automated tests cover the successful add, validation errors, provider failure, duplicate handling, and secret non-disclosure
<!-- AC:END -->

## Implementation Plan

<!-- SECTION:PLAN:BEGIN -->
## Strategy

The add-repository flow must reuse the existing Go onboarding logic in `internal/installer` rather than duplicating provider calls and config writes in TypeScript. The web app must not assume the listener process runs on the same host: it already reads the watched-repositories config from its own filesystem, so the add flow will write that same config and call Forgejo directly, while the listener may run wherever it can read the same config.

Decisions agreed with the user:

- Bundle a dedicated, non-interactive Go onboarding binary with the web app; do not invoke `go run` or assume a Go toolchain at runtime.
- Communicate with that binary as one JSON document over stdin and one JSON result over stdout. The token never appears in argv, the environment, HTML, responses, or logs.
- Build the binary with a `just` target into `web/bin/`, let `just run-web` depend on it, and allow `ONBOARD_BIN` to override the path in deployment.
- Read the listener base URL from `INSTALL_LISTENER_URL` in the web server (default `http://localhost:9797`); do not add it to the form.
- Reuse `installer.Onboard` end to end: webhook first (generated secret, provider webhook), config second (atomic write). Duplicate detection moves into the shared installer path.
- A successful add appears immediately in the watched page because the page re-reads the config per request. The listener still needs a restart/reload to accept deliveries; the success message must say so.

## Design

### Go: bundled onboarding command

Add `src/cmd/onboard`, a machine-facing command distinct from the human `cmd/install`:

- Read a size-limited JSON request from stdin:
  ```json
  {
    "provider": "forgejo",
    "repository": "owner/name",
    "forgejoUrl": "https://forgejo.example.com",
    "listenerUrl": "https://listener.example.com",
    "watchedConfig": "/path/to/watched.yaml",
    "token": "repo-access-token"
  }
  ```
- Validate the request with the existing installer helpers and call `installer.Onboard` with prompts disabled (`Out` discarded). Add an `Options.Provider` preset so `Run` does not read the provider prompt; keep `cmd/install` behavior unchanged.
- Write exactly one JSON result to stdout:
  - success: `{"ok":true,"project":"...","repository":"...","webhookUrl":"...","webhookId":1}`
  - failure: `{"ok":false,"code":"validation|already_watched|provider|config|internal","message":"..."}`
- Exit non-zero on failure; never echo the token or the request. Keep error messages safe for display.

Extend `internal/installer.Onboard` with duplicate prevention before any side effect:

- Load the watched config first; a missing file counts as empty.
- If an entry already has the same project or the same repository URL, return a typed `ErrAlreadyWatched` error.
- No webhook is created and the config stays untouched.

### Web: add form and server-side onboarding

Add a form to the Watched repositories page and a POST handler in the web app:

- Fields: provider (Forgejo select), repository as `owner/name` or a repository URL, Forgejo base URL, and access token (`type="password"`, no autocomplete, never re-rendered).
- The server validates and normalizes the repository URL to `owner/name`, validates the Forgejo base URL as absolute http(s), requires a token, and rejects unsupported providers.
- An injectable onboarding runner spawns `ONBOARD_BIN` (default `<web root>/bin/minas-tirith-onboard`), writes the JSON request to stdin, enforces a timeout (60s), parses the JSON result, and defensively redacts the token from any surfaced stderr or message.
- A process-wide mutex serializes web add requests so two submissions cannot race into duplicate webhooks.
- Success: redirect (303) back to `/` with the added project and show a banner that includes the listener-restart reminder.
- Failure: re-render the watched page with a readable error; preserve provider, repository, and Forgejo URL, never the token. `already_watched` renders as a clear, non-error-looking result.
- Do not log request bodies. Do not place the token in query parameters or hidden fields.

The watched config path is the one the web app already reads (`WATCHED_CONFIG`), so the binary and the page always agree. `INSTALL_LISTENER_URL` is the only additional server setting.

### Build and deployment

- Add `just build-onboard`:
  ```text
  go build -o ../web/bin/minas-tirith-onboard ./cmd/onboard
  ```
  resolved from `src/`.
- Make `just run-web` depend on `build-onboard`; add `web/bin/` to `.gitignore`.
- `ONBOARD_BIN` overrides the default binary path. A missing binary produces a readable page error, not a crash.
- Deployment must place the binary next to the web app (or set `ONBOARD_BIN`) and mount the watched config where both the page and binary read/write it. The listener can run elsewhere but must read that same config.
- Update `web/README.md` and `spec/system.md`: the Web UI is no longer read-only; it lists and adds repositories and still never renders secrets or tokens.

### Tests

Go:

- `cmd/onboard`: success with `provider.Fake`, validation failure, provider failure, already-watched, and token non-disclosure in stdout/stderr.
- `installer.Onboard`: duplicate by project and by URL; no webhook and no config change on rejection.
- `installer.Run`: preset provider skips the prompt.

Web:

- Form parsing/normalization: owner/name, https URL, `.git` suffix, invalid URL, missing fields, unsupported provider, non-http(s) Forgejo URL.
- Onboarding service with a fake runner: success, provider error, duplicate, timeout, token redaction, serialization of concurrent adds.
- Page/controller: form renders with masked token, success redirects and shows the banner, errors re-render with non-secret fields preserved, and no secret/token appears in HTML or responses.

### Acceptance-criteria mapping

1. Form collects provider, repository (owner/name or URL), Forgejo base URL, and masked token.
2. Submitting spawns the bundled Go binary, which calls `installer.Onboard`: generated secret, provider webhook, atomic config write; no duplicated logic.
3. The watched page re-reads the config on redirect, so the repository appears with no manual edit or CLI run.
4. A provider or config failure returns the installer's error; `Onboard` creates no config entry when the webhook fails, and `AddOrUpdate` writes atomically after validation.
5. Token travels only over stdin; the binary and web never echo or log it; tests assert absence from output and HTML.
6. `installer.Onboard` rejects an existing project or URL before side effects; the web service serializes adds and shows a clear already-watched result.
7. Tests cover success, validation, provider failure, duplicate handling, and secret non-disclosure as listed above.

## Risks and boundaries

- The listener does not hot-reload the watched config; the page updates immediately, but accepting deliveries still requires a listener restart/reload.
- The web host must be able to reach Forgejo and read/write the watched config; this is a deployment requirement, not a listener co-location assumption.
- The in-process mutex serializes web adds only; concurrent `cmd/install` runs can still race, which is existing CLI behavior and out of scope.
- Building the binary requires the Go toolchain at build time only, never at web runtime.
<!-- SECTION:PLAN:END -->

## Implementation Notes

<!-- SECTION:NOTES:BEGIN -->
Implemented the add flow end to end. Go: Options.Provider preset; installer.Onboard rejects duplicate project/URL before side effects (ErrAlreadyWatched) and returns typed ProviderError/ConfigError; new cmd/onboard reads one JSON request from stdin and writes one JSON result, reusing installer.Onboard and config.DefaultWebhookEvents. Web: add form on the watched page, repository/URL normalization, injectable process runner (stdin JSON, 60s timeout, token redaction), serialized OnboardingService, POST handler with 303 redirect and readable failure/duplicate states; ONBOARD_BIN and INSTALL_LISTENER_URL settings; just build-onboard and run-web dependency. Docs updated. Verification: go test ./... passes; npm test 85 passed/3 skipped; npm run build and lint pass; manual binary smoke test confirmed already_watched before side effects, provider failure with no token echo, and unchanged config.
<!-- SECTION:NOTES:END -->

## Final Summary

<!-- SECTION:FINAL_SUMMARY:BEGIN -->
Added repository onboarding to the operator web UI. The Watched repositories page now has an add form (provider, repository owner/name or URL, Forgejo base URL, masked access token); its POST handler validates and normalizes the form and runs a bundled non-interactive Go helper (src/cmd/onboard) that reuses installer.Onboard: generated webhook secret, provider webhook, atomic watched-config write. Duplicate projects/URLs are rejected before side effects, adds are serialized, failures re-render with readable messages, and the token travels only over stdin and is redacted from surfaced errors. Storage: watched repositories live only in the declarative YAML watched config (WATCHED_CONFIG, default src/watched.yaml) with project/secret/token/url entries; the webhook lives on Forgejo; Postgres holds lifecycle work state only. Verification: go test ./... passes; web npm test 85 passed/3 skipped; npm run build and lint pass; manual binary smoke test confirmed duplicate rejection before side effects, provider failure without token echo, and an unchanged config.
<!-- SECTION:FINAL_SUMMARY:END -->
