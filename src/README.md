# Minas Tirith

Event-driven services that connect repository activity to autonomous
agents: an event listener that receives repository webhooks and starts
the agent workflows they trigger on Temporal, and an agent worker that
executes those workflows durably.

Two binaries, one Go module (`minas-tirith`, built with the Go standard
library, the Temporal Go SDK, a YAML parser for the declarative config,
and cobra for the installer's command line):

- **`cmd/listener`** — the webhook event listener. Receives webhooks
  (Forgejo today, other providers one adapter away), verifies their
  authenticity, drops duplicate deliveries, and starts the agent
  workflows the events trigger on Temporal.
- **`cmd/worker`** — the agent execution service. A pure Temporal worker:
  it polls task queues and executes the registered agent workflows and
  activities. It opens no inbound port and receives no webhooks; the
  listener starts the workflows.
- **`cmd/install`** — the interactive installer that onboards a
  repository: it creates the webhook and records the repository in the
  watched-repositories config (see [Installer](#installer)).

Deployments that run agents point the repository webhooks at the listener
and run the worker alongside it; the worker connects to the same Temporal
server and executes the workflows the listener starts.

## Running

```sh
cd src
go run ./cmd/listener
go run ./cmd/worker
```

Configuration is environment variables and flags — no code changes
needed. Flags win over environment variables, environment variables over
`.env` values, `.env` values over defaults — for local development,
both binaries load a [`.env` file](#local-development-env) from the
working directory. The watched repositories and their webhook secrets
are declarative: they come from a config file (see
[Watched repositories](#watched-repositories)), not from flags or
environment variables.

| Environment variable | Flag | Default | Description |
| --------------------- | ---- | ------- | ----------- |
| `LISTEN_ADDR` | `-listen` | `:9797` | Address the webhook endpoint listens on (listener only) |
| `WATCHED_CONFIG` | `-watched-config` | `watched.yaml` | Path to the declarative watched-repositories config file; falls back to `watched.yaml` in the working directory when unset (the committed dev config when running from `src/`) |
| `DEDUPE_TTL` | `-dedupe-ttl` | `24h` | How long event identities are remembered for duplicate suppression (listener only) |
| `TEMPORAL_HOST_PORT` | `-temporal-host-port` | `localhost:7233` | Temporal frontend gRPC address |
| `TEMPORAL_NAMESPACE` | `-temporal-namespace` | `default` | Temporal namespace |
| `TEMPORAL_TASK_QUEUE` | `-temporal-task-queue` | `minas-tirith` | Base task queue; each agent polls `<queue>-<template>` |
| `FORGEJO_URL` | `-forgejo-url` | `http://localhost:3000` | Forgejo/Gitea instance the agent activities access repositories on (worker only) |
| `FORGEJO_TOKEN` | `-forgejo-token` | — | Forgejo access token for agent repository access (required once agent workflows consume the provider client; TASK-7/8 wire it in) |
| `LLM_BASE_URL` | `-llm-base-url` | `https://api.mistral.ai/v1` | OpenAI-compatible LLM API the agent activities reason through (worker only; any OpenAI-compatible endpoint — Mistral, OpenAI, Ollama, vLLM, LM Studio, OpenRouter — works) |
| `LLM_API_KEY` | `-llm-api-key` | — | LLM provider API key for agent reasoning (required once agent workflows consume the LLM client; TASK-7 wires it in) |
| `LLM_MODEL` | `-llm-model` | `mistral-small-latest` | Model requested for agent reasoning (worker only) |
| `POSTGRES_DSN` | `-postgres-dsn` | — | Postgres connection string for the lifecycle state store (worker only; the dev value is in `.env.example`, the dev database is `just postgres-up`) |

Example:

```sh
go run ./cmd/listener   # loads the default dev config, watched.yaml
go run ./cmd/worker     # pure Temporal worker, no webhooks
```

### Local development: `.env`

Both binaries load a `.env` file from the working directory (`src/`)
at startup, before flags and defaults resolve — one place for local
values instead of exporting variables in every shell session:

```sh
cp .env.example .env   # then fill in your local values
```

- The committed [`.env.example`](.env.example) lists every supported
  variable with its default and a comment; the values shown are the
  built-in defaults, so a fresh copy is a working local setup.
- `.env` is gitignored: local secrets stay out of the repository.
- The precedence above is unchanged: flags win, then shell environment
  variables, then `.env` values, then defaults. The file fills gaps —
  it never overrides a variable the shell has already set.
- A missing `.env` is not an error: defaults, environment variables,
  and flags work exactly as before.
- `just run-listener` and `just run-worker` run the binaries in
  `src/`, so both load the same `.env` — no extra shell setup.

The file is parsed, not sourced: `KEY=VALUE` lines, blank lines and
`#` comments, optional `export ` prefixes, and single- or double-quoted
values. The header of `.env.example` spells out the exact rules.

Both binaries shut down gracefully on SIGTERM/SIGINT: the listener drains
its webhook server, and the worker stops its Temporal workers, letting
in-flight workflow and activity tasks finish before the process exits.

### Watched repositories

The watched repositories and their webhook secrets live in the
declarative config file `WATCHED_CONFIG` points at — a YAML document
listing every repository the listener accepts, each with its own webhook
secret:

```yaml
repos:
  - project: BeanieGenie
    secret: s3cret
    token: beanie-forgejo-token
  - project: Garden
    secret: another-secret
```

- `project` is the project name the repository is watched as — the
  `{project}` segment of the webhook route; the repo `root/BeanieGenie`
  is watched as `BeanieGenie`.
- `secret` is that repository's webhook secret: deliveries are verified
  with the secret of the project they are addressed to, so every
  repository can have its own. There is no shared fallback.
- `token` is that repository's own provider access token, used for
  provider API calls on its behalf (reading and writing repository
  content, creating webhooks). It is optional — the listener only needs
  the webhook secret — and, like the secret, per repository with no
  shared fallback.

A config file that declares no repositories, or entries without a
project or secret, fails startup with every problem listed at once.
JSON parses too (YAML is its superset). The file is the deployment's
single declarative source: in Kubernetes, mount it from a ConfigMap and
point `WATCHED_CONFIG` at the mounted path. The listener loads it
through the `internal/configstore` `Store` interface — a future operator
or CRD-backed store implements the same interface and replaces the file
without touching the listener.

For local development the repository ships a default:
[`watched.yaml`](watched.yaml) next to `go.mod` watches the local dev
Forgejo instance's `BeanieGenie` with the dev webhook secret used in
the wiring examples below. Running from `src/`, both binaries load it
automatically when `WATCHED_CONFIG` is unset — no flags, no env. It is
a development convenience only: point `WATCHED_CONFIG` at your own file
for anything else, and change the secret before any real use.

### Web UI

The [`web/`](../web) directory holds a small NestJS application that
serves the operator UI as server-rendered HTML — no separate SPA build.
It has one page today, **Watched repositories** at the default route
(`/`), behind a persistent left-hand navigation bar. The page lists the
project names from the same watched-repositories config the listener
uses; it is read-only, and it never renders webhook secrets or access
tokens from that config.

```sh
cd web
npm install
npm run start   # http://localhost:3001
```

The page reads `WATCHED_CONFIG` when set and otherwise falls back to
this directory's [`watched.yaml`](watched.yaml), so it shows the same
development repositories as the listener with no extra setup. An empty
config shows an empty state, and an unreadable or unparsable one shows a
clear error state instead of crashing. Run the web tests with
`npm test` (or `just test-web` from the repository root); the Go test
suite stays `just test`.

### Installer

`cmd/install` onboards a repository interactively, so connecting a
repository does not mean hand-editing the config file:

```sh
go run ./cmd/install
```

Before onboarding, make sure Forgejo can reach the listener. The
installer does not prompt for the listener URL; it is configuration:
`--listener-url` / `INSTALL_LISTENER_URL`, defaulting to
`http://localhost:9797`. That default only works when Forgejo and the
listener share a network namespace. With the bundled
`forgejo/docker-compose.yaml`, Forgejo runs in a container, so give the
installer the host-mapping address instead:

```sh
go run ./cmd/install --listener-url http://169.254.1.2:9797
```

The container must also allow that address; the committed compose file
does (`FORGEJO__webhook__ALLOWED_HOST_LIST=private,169.254.0.0/16`, see
[Wiring up Forgejo](#wiring-up-forgejo)). After onboarding, confirm the
first delivery succeeded in the repository's webhook settings (Recent
Deliveries). A delivery error naming `webhook can only call allowed
HTTP servers` or a connection failure means Forgejo cannot reach the
listener URL: correct `--listener-url`, delete the unusable webhook, and
rerun the installer.

The prompt flow asks three questions (the listener URL is supplied as
configuration, not asked for):

1. **Git provider** — Forgejo is the only provider offered today,
   preselected; answer with its number or name.
2. **Repository** — as `owner/name` (e.g. `root/BeanieGenie`). The
   answer is validated and re-prompted until both parts are valid
   names (letters, digits, `.`, `_`, `-`).
3. **Access token** — that repository's own provider token. On a
   terminal the input is hidden and never echoed; when stdin is piped
   the token is read as an ordinary line, so scripts can drive the
   flow.

Every answer can be preset with a flag or environment variable —
`--provider`/`INSTALL_PROVIDER`, `--repo`/`INSTALL_REPO`,
`--token`/`INSTALL_TOKEN` — and a preset answer is not asked for. The
flags follow the usual precedence (flag, then environment variable,
then the built-in default); a token passed as a flag is visible in the
process list, so prefer the hidden prompt or `INSTALL_TOKEN`.

After the answers, the installer connects the repository in two steps:

1. **Creates the webhook** on the provider with a freshly generated
   secret (32 random bytes, hex-encoded), targeting the listener's
   webhook route `{listener}/v1/{project}/webhooks/{provider}`, where
   `{project}` is the repository name. It subscribes to the events the
   agents need: pushes, issue comments, merge request comments, and
   merge request reviews — the same selection as the manual wiring
   above.
2. **Writes the repository entry** — project, the generated secret,
   and the per-repo token — to the watched-repositories config file, so
   the listener watches it. Restart the listener afterwards: it loads
   the watched repositories at startup.

It prints a summary naming the repository, the webhook URL, and the
config file; the token and the secret are never printed. The webhook is
created before the config is written, so a failed webhook creation
leaves no config entry behind. If the config write fails, the error
names the webhook that now exists on the repository, so it can be
removed.

| Flag | Environment variable | Default | Description |
| ---- | -------------------- | ------- | ----------- |
| `--forgejo-url` | `FORGEJO_URL` | `http://localhost:3000` | Forgejo/Gitea instance the webhook is created on |
| `--listener-url` | `INSTALL_LISTENER_URL` | `http://localhost:9797` | Listener base URL webhook deliveries target. It must be reachable **from Forgejo**, not just from the machine running the listener: `localhost` only works when both share a network namespace. With the bundled rootless-podman Forgejo, use `http://169.254.1.2:9797`. |
| `--watched-config` | `WATCHED_CONFIG` | `watched.yaml` | Watched-repositories config file to write |
| `--webhook-events` | `INSTALL_WEBHOOK_EVENTS` | the agent event set | Comma-separated webhook events to subscribe |

The prompt flow and the onboarding steps live in `internal/installer`
over injectable input and output streams and an injectable provider
client, so the whole flow is unit-tested without a terminal or a live
Forgejo.

### Temporal server

Both binaries need a Temporal server: the listener starts workflows on it,
the worker executes them.

- **Local development**: the Temporal CLI runs a self-contained dev server
  (web UI at http://localhost:8233):

  ```sh
  temporal server start-dev
  ```

  The defaults (`localhost:7233`, namespace `default`) match it.
- **Self-hosted production**: run a Temporal cluster via
  [Temporal's docker-compose setup](https://docs.temporal.io/self-hosted-guide/docker-compose)
  and point `TEMPORAL_HOST_PORT`/`TEMPORAL_NAMESPACE` at it.
- **Temporal Cloud**: set `TEMPORAL_HOST_PORT` to your cloud namespace's
  host and `TEMPORAL_NAMESPACE` accordingly.

## Webhook route

The endpoint is `POST /v1/{project}/webhooks/{provider}` (listener only;
the worker opens no inbound port).

- `{project}` is the watched project name (the repository name), e.g. the
  repo `root/BeanieGenie` is watched as `BeanieGenie`.
- `{provider}` selects the payload adapter: `forgejo` (Forgejo instances)
  and `gitea` (same wire format, different header names) are built in. New
  providers are one `RegisterProvider` call away in `internal/server`.

Deliveries for projects that are not declared in the watched config, or
unknown providers, return `404`. Unauthenticated deliveries — signed with
any secret other than the addressed project's — return `401`. Deliveries
the listener does not care about (other event types, comment edits,
plain issue comments) return `200` so the provider does not redeliver
them.

A `GET /healthz` endpoint reports liveness.

## Wiring up Forgejo

1. **Allow webhooks to reach local services.** Forgejo only delivers webhooks
   to explicitly allowed hosts (`webhook.ALLOWED_HOST_LIST`, default
   `external`). The instance in `forgejo/docker-compose.yaml` sets:

   ```yaml
   - FORGEJO__webhook__ALLOWED_HOST_LIST=private,169.254.0.0/16
   ```

   `169.254.0.0/16` covers the host-mapping address used by rootless podman
   networking (see below); restart the container after changing this.

2. **Create a repository webhook** (Settings → Webhooks on the repo, or via
   the API) with:
   - Target URL: `http://169.254.1.2:9797/v1/BeanieGenie/webhooks/forgejo`
   - Method: `POST`, Content type: `application/json`
   - Secret: the repository's `secret` as declared in the watched config
     file
   - Trigger on: **Push events**, **Issue comments** and **Pull request
     comments** (these carry merge request conversation comments), and
     **Pull request reviews** (`pull_request_review_comment` /
     `pull_request_review_approved` / `pull_request_review_rejected`).
     The review events are what carries inline diff comments: Forgejo sends
     no per-comment webhook for comments left during a review, and the
     review payload itself carries neither the comment bodies nor their
     file/line positions (forgejo#7935/#7966), so the agent resolves them
     through the pulls reviews API (`ListMergeRequestReviewComments`).

   `169.254.1.2` is the address the Forgejo container uses to reach services
   on the host when running under rootless podman (pasta networking). If
   Forgejo runs elsewhere, use the address that reaches the listener, port
   `:9797` (the default `LISTEN_ADDR`).

   Via the API (the `events` field must be included on every PATCH, or the
   event selection is reset):

   ```sh
   curl -X POST -H "Authorization: token $TOKEN" \
     -H "Content-Type: application/json" \
     http://localhost:3000/api/v1/repos/root/BeanieGenie/hooks -d '{
       "type": "gitea", "active": true,
       "events": ["push", "issue_comment", "pull_request_comment",
                  "pull_request_review_comment", "pull_request_review_approved",
                  "pull_request_review_rejected"],
       "config": {"url": "http://169.254.1.2:9797/v1/BeanieGenie/webhooks/forgejo",
                   "content_type": "json", "secret": "s3cret"}
     }'
   ```

## Dispatched events

All events are provider-agnostic — no Forgejo payload format leaks through.
The listener's event bridge (`internal/worker/bridge.go`) subscribes to the
dispatcher and starts the triggered workflows on Temporal:

```go
bridge := worker.NewEventBridge(starter, starter.Triggers())
srv.Subscribe(func(ctx context.Context, ev event.Event) {
    if err := bridge.HandleEvent(ctx, ev); err != nil {
        slog.Error("failed to start workflow", "error", err, "event", ev.Summary())
    }
})
```

Handlers run asynchronously, one goroutine per subscriber per event, with a
context detached from the webhook request — slow workflow starts never delay
the webhook response. The listener also ships with a logging consumer that
prints every dispatched event.

### Duplicate deliveries

Forgejo redelivers failed deliveries, and redeliveries get fresh delivery
IDs, so delivery IDs cannot be used for deduplication. Instead every event
carries a stable identity (`Event.DedupeKey`: provider + repository + commit
SHA or comment ID). The listener keeps a TTL window (`DEDUPE_TTL`, default
24h) and drops duplicates before dispatching, so a redelivered push or
comment is dispatched exactly once. The store is in-memory: a restart
forgets the window. The workflow start additionally deduplicates at the
Temporal level (see below), so an event re-dispatched across a restart maps
back to the same workflow execution.

## Agent worker

`cmd/worker` is the Temporal execution layer for the autonomous agents
(TASK-2 refinement, TASK-3 implementation). It is a pure Temporal worker:
it opens no inbound port and receives no webhooks. The listener starts the
workflows; the worker executes them.

- **Templates**: an agent type is a `worker.Template` — its workflow and
  activity implementations plus the repository events that should start
  them (`internal/worker`). The worker's runner registers each template on
  its own task queue (`TEMPORAL_TASK_QUEUE` + `-` + template name) and
  starts one Temporal worker per template. The listener registers the same
  templates on a `worker.Starter` to learn the workflow-to-task-queue
  mapping and the event triggers. A new agent type is one `Template`
  implementation plus one `Register` call in each binary; the worker core
  and lifecycle management stay untouched.
- **Event triggers**: the listener's event bridge
  (`internal/worker/bridge.go`) subscribes to its dispatcher and starts the
  triggered workflows on Temporal. Workflow IDs derive from the event
  identity (`<workflow>-<event DedupeKey>`), and starts use Temporal's
  "allow duplicate failed only" reuse policy: the same event dispatched
  twice starts the workflow once, while a workflow that failed can re-run.
  Duplicate starts are recognized and logged, not treated as errors.
- **Backlog routing** (`internal/worker/backlog`): the one decision point
  that classifies the backlog.md files a commit adds or modifies as a
  task (`type: task`) or a user story (any other type, e.g. `type:
  feature`), reading the file frontmatter at the commit. The id does not
  decide: the backlog CLI names every item `TASK-NNN`, stories included,
  so the frontmatter type is the only task-vs-story signal. The event
  bridge runs the classification as the shared
  `backlog.classifyCommit` activity before any workflow starts, and each
  backlog agent registers an *activity trigger* (`Trigger.Classify` plus
  `Trigger.Route`) that starts only for its own file kind. A task-only
  commit starts the implementation agent, a story-only commit the review
  agent, and a mixed commit starts each exactly once. Commits that touch
  no backlog file, and commits on any agent branch (`refine/*` or
  `implement/*`, see `backlog.IsAgentBranch`), start neither agent.
  The activity crosses a Temporal boundary, so the boundary is typed on
  both sides: it takes the dispatched `event.Event` (the type the bridge
  serializes and the worker decodes), it runs on the task queue of the
  template that registered it (no worker polls the base queue), and its
  result is decoded into the `Trigger.ClassifyResult` value the trigger
  declared before `Route` sees it.
- **`userStoryReviewWorkflow`** (`internal/worker/userstoryreview`): the
  first template: the TASK-2 autonomous refinement agent. Commit events
  that add or modify a user story start it with the commit's payload
  (repository, branch, SHA, message, changed files) and the story paths
  the shared classification found. For every story the commit added or
  modified it fetches the story content,
  generates implementation tickets with the LLM, and opens a
  refinement merge request: a `refine/<story-slug>-<short-sha>` branch
  carrying the tickets as backlog.md files, proposed into the branch
  the commit landed on, with a description summarizing the refinement
  and any questions the agent has for the user. Commits on any agent
  branch are declined (the agent never refines its own tickets).
  Comment handling is TASK-11; inline review (diff) comments,
  which Forgejo delivers only as review-submission events without
  positions, are resolved through the provider API (TASK-17). One review
  event processes every review comment no earlier run answered — oldest
  first, one response each — and any later comment or review event on
  the same merge request rescans for review comments that arrived
  without a webhook of their own (TASK-18). The same loop answers the
  implementation agent's refiner hand-off on an `implement/*` draft MR
  (TASK-30): it refines the task the MR implements and commits the answer
  to the MR's branch, as described under the implementation agent below.
- **`taskImplementationWorkflow`** (`internal/worker/taskimplementation`):
  the TASK-3 autonomous implementation agent. Commit events that add or
  modify a backlog task start it with the commit's payload and the task
  paths the shared backlog routing found, so a story-only commit never
  starts it. For every task the workflow reads the task at the commit,
  lists the repository, seeds the context with the files the task is
  likely to touch, lets the model request more repository context until
  it proposes (the bounded context loop, see below), and asks the LLM to
  implement it with the versioned implementation prompt (`prompt.go`,
  `ImplementationPromptVersion`). The model answers with a structured
  outcome — a complete implementation, or a partial one with its reason
  and open questions — and the proposed file changes, which the workflow
  commits to an `implement/<task-slug>-<short-sha>` branch.
  The result reports per task whether the implementation is complete or
  partial, the branch, the changed files, and the reason when partial;
  a partial implementation with no safe change still gets its branch, so
  the merge request step (TASK-24) can open a draft MR and hand the task
  back to the refinement agent.

  The implementation agent end to end:
  - **Trigger**: a push that adds or modifies a backlog task (`type:
    task`) under `backlog/tasks/`. The shared backlog classification
    decides this before the workflow starts; story-only commits start
    the review agent instead. Ordinary commits on any agent branch
    (`refine/*`, `implement/*`) start neither agent, so the agents never
    re-trigger on their own output. The one exception is the refiner's
    answer commit on an `implement/*` draft MR: its message carries the
    shared `Answer refiner hand-off on implementation MR` marker, so it
    routes to the resume run below instead of being discarded. The
    workflow still verifies the commit against the lifecycle state before
    acting.
  - **Context protocol** (TASK-26): the model selects its own
    repository context instead of receiving a fixed slice. Each reply is
    one JSON object parsed by `ChatJSON` (the LLM client is single-shot;
    native tool calling is a deliberate follow-up). A reply with
    `"outcome": "request"` carries context requests the workflow
    executes through the repository tooling activities and feeds back:
    `{"kind": "list", "path": "src/worker"}` lists a directory,
    `{"kind": "search", "query": "slog"}` finds files whose path
    contains the query (`SearchRepository`, a listing-based search), and
    `{"kind": "read", "paths": ["src/a.go"]}` reads specific files (a
    missing file is reported, not fatal). The first prompt is seeded
    with the TASK-23 heuristic — the files the task names, then the top
    of the listing — so a task that names its files needs no extra
    rounds.
  - **Context bounds**: the loop runs at most `maxContextRounds` (3)
    request rounds, then one propose-only round that cannot issue
    requests; the context as a whole is bounded by
    `maxContextBudgetBytes` (4 MiB), on top of the per-file
    (`maxContextFileBytes`, 64 KiB) and per-seed-file
    (`maxContextFiles`, 40) limits. A request that would exceed the
    budget is refused, and the model is told which requests were
    refused. Neither bound fails the run: the round bound and the
    refused requests are named in a partial outcome's reason (and in
    `TaskImplementation.ContextRefusals`), so a context-starved result
    is never misreported as missing information. The prompt states that
    a missing-context partial is valid only after requests were tried.
    Every request runs as an activity, so the workflow body stays
    deterministic, and the branch is created only after the loop.
  - **Prompt**: the versioned `ImplementationPrompt`
    (`task-implementation/v2`) — inspect the repository until the task
    can be implemented, implement it against the code it is shown,
    respect every acceptance criterion, and report either a `complete`
    outcome or a `partial` one with a reason and open questions.
  - **Branch**: the changes are committed to
    `implement/<task-slug>-<short-sha>`, branched from the task commit.
  - **MR**: a **complete** implementation opens a regular merge request
    from the `implement/*` branch to the branch the task commit landed
    on, titled `Implement <TASK-ID>: <title>` and linking the
    implemented task in its description. A **partial** implementation
    opens a **draft** MR carrying the work done so far, whose
    description states why the task could not be fulfilled and lists
    the open questions.
  - **Draft/refiner fallback**: on a draft MR the agent also posts a
    comment tagging the refiner agent (`@refiner`,
    `RefinerAgentHandle`) with the reason and the open questions. The
    refinement agent's merge request comment loop takes the hand-off as
    its trigger when the MR is a draft whose head branch is
    `implement/*` and whose title is `Implement (draft) ...`: it
    identifies the task the MR implements from the title, reads the
    hand-off and that task file, answers the open questions in the task,
    commits the updated task to the MR's `implement/*` branch, and posts
    a response that states what it refined and why. That answer commit
    is the deliberate hand-off back: the resume run (TASK-31) reads the
    lifecycle state, verifies this commit is the recorded refiner answer,
    records `implementation_resumed`, implements the refined task against
    the existing branch, and updates the **same** merge request rather
    than opening a duplicate. A complete outcome replaces the draft title
    with `Implement <TASK-ID>: <title>` through the provider's merge
    request update (the Forgejo draft marker lives in the title, so this
    is what makes it ready for review); a still-partial outcome updates
    the description, posts a fresh `@refiner` hand-off, and returns the
    state to `awaiting_refiner`, so the cycle can continue on that MR.
    When the refiner cannot answer a hand-off (it says a human decision
    is needed, or produces no task change), the MR is parked in
    `awaiting_user`: the refiner posts a response asking the user for the
    decision, and a user answer on that same MR re-enters the refiner
    flow. A still-partial resume is also limited to
    `lifecycle.MaxHandOffRounds` refiner rounds; past that bound the
    implementation agent updates the MR with a user-input request and
    parks it for a human instead of tagging the refiner again. Complete
    implementation MRs (`Implement ...`, non-draft) never involve the
    refiner, and user-created MRs stay outside the loop.
  - **Result**: `Result.MergeRequestURL` carries the first opened MR,
    and every `TaskImplementation.MergeRequest` reports its own MR
    (number, title, URL, draft state, refiner comment); the workflow
    logs the chosen outcome (complete/regular MR or partial/draft MR)
    per task.

Workflows can also be started manually, e.g. for testing:

```sh
temporal workflow start --task-queue minas-tirith-userstoryreview \
  --type userStoryReviewWorkflow \
  --input '{"repository":"root/BeanieGenie","branch":"main","sha":"8ef0de217a18","message":"Refine story"}'

temporal workflow start --task-queue minas-tirith-taskimplementation \
  --type taskImplementationWorkflow \
  --input '{"repository":"root/BeanieGenie","branch":"main","sha":"8ef0de217a18","task_paths":["backlog/tasks/task-19 - Implement login.md"]}'
```

Execution is visible in the Temporal UI (http://localhost:8233 for the dev
server) or CLI (`temporal workflow list`).

## Lifecycle state

The implementation and refiner agents hand one draft merge request back and
forth, but each Temporal execution sees only the event that started it. The
durable answer to "which task commit started this, which work commit is
current, is a refiner answer pending, is this ready for review?" lives in
Postgres, in the `internal/worker/lifecycle` package: a versioned
`lifecycle.State` row per task implementation, its validation, the legal
transitions, and the store that applies them atomically.

The merge request and its branch stay the work artifact. Its title and
description are human prose; nothing parses them for state. The database row
is the source of truth, written only by the agents' activities.

### State model (v1)

`lifecycle.StateVersion` is `1`. A persisted row with any other version is
refused by `State.Validate` with `ErrUnknownVersion`, never guessed at.

Statuses (`lifecycle.Status`), in life-cycle order:

| Status | Meaning |
| --- | --- |
| `implementation_started` | Branch exists; no merge request yet |
| `awaiting_refiner` | Partial implementation; draft MR carries an open refiner hand-off |
| `awaiting_user` | Partial implementation parked for a human decision: the refiner could not answer, or the hand-off bound is spent |
| `refiner_answer_recorded` | Refiner answered the hand-off; answer commit is on the branch, no resume run yet |
| `implementation_resumed` | A resume run is acting on a recorded refiner answer |
| `ready_for_review` | Complete implementation; terminal for the cycle |
| `terminal_failure` | Non-retryable failure; terminal for the cycle |

A row carries the implementation key (provider, repository, `implement/*`
branch), the task id and file path, the base branch and the task commit the
implementation started from, the MR number and URL once submitted, the work
commits in application order (the last is current), the hand-off comment and
round number, the latest refiner answer commit and comment id, the status,
the last update time, and a failure reason for `terminal_failure`.
`State.Validate` rejects missing required fields and internally inconsistent
ones (an MR number without a URL, a refiner answer without a hand-off, a
failure reason outside `terminal_failure`, a status that lacks its required
MR, work commit, hand-off, or answer). `NewState` builds the initial
`implementation_started` row.

The legal moves are the declarative transition matrix in `machine.go`; any
move absent from it is illegal and refused with `ErrIllegalTransition`,
never coerced. The terminal statuses have no outgoing edge, but their rows
persist as the cycle's audit trail.

```text
implementation_started
        |  (implementation agent, after MR submission)
        +--> ready_for_review      complete
        +--> awaiting_refiner      partial (draft MR)
                  |  (refiner agent answers)
                  +-----------------------------+
                  |                             |
                  |  (refiner cannot answer)    v
                  +--> awaiting_user      refiner_answer_recorded
                              |                   |  (TASK-31 resume run starts)
                              |  (user answers)   v
                              +--------> implementation_resumed
                                                  +--> ready_for_review   resumed implementation completes
                                                  +--> awaiting_refiner   still partial; next round
                                                  +--> awaiting_user      hand-off bound spent
                                                  +--> terminal_failure   non-retryable failure
```

| # | From | To | Writer | When |
| --- | --- | --- | --- | --- |
| 1 | `implementation_started` | `ready_for_review` | implementation agent | outcome record after MR submission, complete |
| 2 | `implementation_started` | `awaiting_refiner` | implementation agent | outcome record after MR submission, partial (draft) |
| 3 | `awaiting_refiner` | `refiner_answer_recorded` | refiner agent | implementation-draft hand-off answered |
| 3a | `awaiting_refiner` | `awaiting_user` | refiner agent | hand-off cannot be answered (needs user input or no task change) |
| 3b | `awaiting_user` | `refiner_answer_recorded` | refiner agent | user answer on the parked MR refined into the task |
| 4 | `refiner_answer_recorded` | `implementation_resumed` | TASK-31 | resume run starts for the answered hand-off |
| 5 | `implementation_resumed` | `ready_for_review` | TASK-31 | resumed implementation completes |
| 6 | `implementation_resumed` | `awaiting_refiner` | TASK-31 | resumed implementation still partial; next round |
| 6a | `implementation_resumed` | `awaiting_user` | TASK-31 | hand-off bound spent; parks for a human |
| 7 | `implementation_resumed` | `terminal_failure` | TASK-31 | terminal, non-retryable failure |

Transitions 1–3 and 3a–3b are written by the agents shipped in this
repository. Transitions 4–6a are written by the implementation agent's
resume route (TASK-31): the refiner answer commit routes to a resume run,
which records `implementation_resumed`, reruns the implementation on the
existing branch and MR, then records `ready_for_review`, `awaiting_refiner`,
or — when `MaxHandOffRounds` is spent — `awaiting_user`. Transition 7 is
reserved for a non-retryable resume failure. Every `awaiting_refiner` write
starts a hand-off round and increments `HandOffRound`; the `awaiting_user`
writes do not.

### Source of truth and alternatives

Postgres, owned by the `lifecycle` package, is the state store. The package
owns the schema and every read and write; the worker's activities are the
only access path. The store was chosen because:

- **Real transactions.** One transition is one compare-and-swap update plus
  one audit insert in one transaction, so concurrent writers serialize and a
  loser gets a clean conflict instead of a lost update.
- **Durability beyond any execution or artifact.** Rows survive worker
  restarts, Temporal retention, and the MR's merge or close, which is the
  audit trail the cycle needs.
- **Cross-entity queries.** `List` returns a whole repository board, the
  surface a parent orchestrator reads; per-key stores could only answer
  point lookups.
- **No human-edit failure mode.** Nobody hand-edits a database row, and the
  MR description is no longer a machine artifact.
- **Multi-replica safe.** Postgres was chosen over SQLite deliberately:
  running more than one worker is safe, which SQLite's single-replica
  constraint would forbid.

Rejected alternatives: an **MR description block** (machine state entangled
with human-editable prose, body parsing, no compare-and-swap; its adoption
idea survives as the fallback), a **git side-ref** (durable but branch
clutter, activity-feed noise, and no compare-and-swap), **SQLite on the
worker** (pins the worker to one replica and host volume), and a **Temporal
lifecycle workflow** (engine-as-store: readability coupled to execution
mechanics, retention, and cluster operations, with no cross-entity reads).

### Goose migrations

The schema is defined by the Goose migration set embedded in the worker, not
by Go DDL. Files live at
`internal/worker/lifecycle/migrations/NNNNN_<name>.sql`, each with a
`-- +goose Up` and a `-- +goose Down` section. `00001_initial.sql` creates
`implementations` (one row per key, status and version checks, the
`(repository, status)` index `List` uses) and `lifecycle_transitions`
(append-only audit: one row per applied transition, `from_status = ''` for a
creation, foreign key to the implementation). `00002_awaiting_user_status.sql`
widens the status check with `awaiting_user`; its down migration folds parked
rows back into `awaiting_refiner` so the older constraint still applies.
`00003_service_heartbeats.sql` adds `service_heartbeats` (one liveness row
per service, refreshed by the worker and read by the web UI).

The files are embedded with `//go:embed migrations/*.sql` and applied at
worker startup by `lifecycle.Migrate` (`goose.Up`) through the same `pgxpool`
the store uses, bridged with `pgx/v5/stdlib`. Goose keeps its own
`goose_db_version` ledger, and a Postgres session locker serializes
concurrent worker startups, so two replicas cannot apply a migration twice.
A deployed worker therefore carries its schema history and needs no external
tool or mounted directory.

To add a migration, append the next numbered file (never edit an applied
one):

```sh
cd src
cat > internal/worker/lifecycle/migrations/00002_add_something.sql <<'SQL'
-- +goose Up
ALTER TABLE implementations ADD COLUMN ...;
-- +goose Down
ALTER TABLE implementations DROP COLUMN ...;
SQL
```

It is embedded on the next build and applied at the next worker start. The
operator path runs the same files and ledger through the `goose` CLI via the
justfile recipe (the DSN defaults to the dev database):

```sh
just postgres-migrate            # status
just postgres-migrate up         # apply pending migrations
just postgres-migrate down       # roll back one migration
just postgres-migrate "down-to 0"
POSTGRES_DSN='postgres://...' just postgres-migrate status
```

The dev database itself is `just postgres-up`; the worker reads its DSN from
`POSTGRES_DSN` (see `.env.example`) and refuses to start without it.

### Store API

`lifecycle.NewStore(pool)` wraps one caller-owned `*pgxpool.Pool`. All SQL is
parameterized; callers never supply SQL. The methods:

- `Create(ctx, StartInput) (State, error)` — insert the initial
  `implementation_started` row and its first audit row. Idempotent by
  content: the same start facts return the existing row; different facts are
  `ErrConflict`.
- `RecordTransition(ctx, Key, Transition) (State, error)` — validate the move
  against the matrix and apply it as one compare-and-swap transaction plus
  audit row. A missing key is `ErrNotFound` (never created implicitly); an
  illegal move is `ErrIllegalTransition`.
- `AdoptAndRecord(ctx, Adoption) (State, error)` — the fallback below: adopt
  a row from merge-request facts when none exists, then apply the
  transition; behave exactly like `RecordTransition` when a row exists.
- `Read(ctx, Key) (State, error)` — one row; a corrupt or unknown-version row
  is refused with the model's validation error.
- `List(ctx, repository, status) ([]State, error)` — every implementation in
  a repository, newest update first, optionally narrowed to one status (empty
  lists all). Corrupt rows are refused, never skipped.
- `Migrate(ctx, pool) error` — apply the embedded migration set.

The Temporal surface is `lifecycle.Activities` (`NewActivities(store)`), whose
activity names are `lifecycle.start`, `lifecycle.recordTransition`,
`lifecycle.adopt`, and `lifecycle.read`. Both agent templates register the
set on their own task queue, so workflow bodies stay deterministic and all
database access stays inside activities. `cmd/worker/main.go` opens one pool,
migrates it, and injects one store into both templates.

### Writers and update points

- **Implementation agent** (`taskimplementation`): after
  `CreateImplementationBranch` the workflow records `implementation_started`
  with the branch as key; after `SubmitMergeRequest` it records
  `ready_for_review` (complete, with the MR) or `awaiting_refiner` (partial,
  with the MR, work commit, and hand-off comment). The outcome write uses
  `AdoptAndRecord`, so a lost start write is recovered from the task facts
  instead of failing the run.
- **Refiner agent** (`userstoryreview`): after `ApplyTicketUpdates` on the
  implementation-draft hand-off path and before the response comment, it
  records `refiner_answer_recorded` with the answer commit and the answered
  comment id. It uses `AdoptAndRecord`, adopting the `awaiting_refiner` row a
  pre-store draft MR proves. When it cannot answer the hand-off (the
  interpretation says `needs_user_input`, or produced no task update), it
  records `awaiting_user` and posts a response asking the user for the
  decision on the same MR; a later user answer there moves the row back to
  `refiner_answer_recorded`.
- **Implementation resume route** (TASK-31): a refiner answer commit on
  an `implement/*` branch reads the row and verifies the commit is
  `RefinerAnswerCommit` in `refiner_answer_recorded` before doing work. It
  writes `implementation_resumed`, then `ready_for_review` (complete,
  same MR made ready), `awaiting_refiner` (still partial, new hand-off
  on the same MR), or `awaiting_user` (still partial and
  `HandOffRound >= MaxHandOffRounds`; the MR is updated with a
  user-input request instead of another `@refiner` hand-off). Only
  `refiner_answer_recorded` starts a resume; a replayed or ordinary
  implementation commit does not, so the agent cannot restart itself in a
  loop.
- **A parent orchestrator** (TASK-33 and beyond): calls `Read` and `List` to
  see one implementation or a whole board.

### Concurrency and idempotency

Every `RecordTransition`/`AdoptAndRecord` call is one transaction. It reads
the row `FOR UPDATE`, so writers serialize per key; `State.Apply` validates
the move and produces the next state; the `UPDATE` compares the row against
the status and version just read (the compare-and-swap); the audit row is
inserted in the same transaction. A writer that loses a race sees the
committed row and either replays harmlessly or fails cleanly with
`ErrIllegalTransition`/`ErrConflict`; nothing is resolved by overwriting.
Temporal retries the activity when that happens.

`State.Apply` is idempotent by content: if the row already has the target
status and every payload value the transition records, it returns the row
unchanged and writes nothing. Replaying the same transition — a retried
activity — is therefore a safe no-op. An illegal move in between is never
coerced. Human edits to the merge request title or description have no
interaction with the state at all; that is the defined behavior.

### Fallback and adoption

The MR and branch remain the recovery truth of last resort: git holds the
work and the MR title, branch, and comments identify the task. When a writer
targets a key with no row — a draft MR created before the store, such as
`root/Odin!7` (TASK-006), or a lost first write — `AdoptAndRecord` derives
the state the MR proves (task id from the title, base branch and head branch,
task commit from the short SHA embedded in the `implement/*` branch, work
commits, hand-off comment, and any recorded refiner answer), inserts it with
an audit row, and applies the requested transition on top. A refiner answer
outweighs an open hand-off, which outweighs a bare start. Adoption never
creates a second MR, reverts committed work, or overwrites an existing row; a
concurrent adopter loses the insert to the primary key and applies its
transition to the winner's row. Facts it cannot prove (an unparseable task
id, a branch that embeds no short SHA, an inconsistent row) are refused with
a clear error, never guessed; database errors fail the activity and Temporal
retries it.

## Provider client

Agent workflows reach the repository through `internal/provider`: a
provider-agnostic `Client` interface (implemented by `ForgejoClient`,
speaking the Forgejo REST API that Gitea shares) covering the operations
the autonomous agents need:

- **Read**: fetch a file's content by path and ref (`GetFile`), list every
  file under a directory recursively (`ListFiles`).
- **Write**: create a branch from an existing ref (`CreateBranch`), write
  one or more file changes as a single commit — creating or updating
  each file as needed (`Commit`).
- **Merge requests**: open (`CreateMergeRequest`, as a draft or a regular
  MR — the caller states which), fetch details
  (`GetMergeRequest`, including the draft state), update an existing MR's
  title, description, and draft state (`UpdateMergeRequest` — the resume
  route uses it to make a draft ready, because Forgejo 16 expresses draft
  state in the title rather than in the create/edit payload), list and add
  conversation comments (`ListMergeRequestComments`,
  `AddMergeRequestComment`), and list the inline review comments with
  their file/line positions (`ListMergeRequestReviewComments` — Forgejo
  webhooks do not carry inline positions, so the comment loop resolves
  them through this).
- **Webhooks**: register a repository webhook delivering the chosen
  events, as JSON signed with a secret, to a target URL
  (`CreateWebhook` — the seam the interactive installer uses).

Repositories are addressed by full name (`root/BeanieGenie`); refs are
branch names or commit SHAs, an empty ref meaning the default branch.
Authentication is a provider access token; the worker is configured
through `FORGEJO_URL` and `FORGEJO_TOKEN` (or `-forgejo-url` /
`-forgejo-token`). Provider calls belong in activities, never in
workflow bodies; `provider.Fake` is an in-memory `Client` so activity
tests run without any real API calls.

The client maps 404 responses to `provider.ErrNotFound` (for
`errors.Is`) and every other non-2xx response to `*provider.APIError`;
activity code distinguishes "missing" from "rejected" without parsing
HTTP.

## LLM client

Agent workflows reason through `internal/llm`: a provider-agnostic
`Client` interface (implemented by `ChatCompletionsClient`, speaking
the OpenAI-compatible Chat Completions API that Mistral — the default —
OpenAI, Ollama, vLLM, LM Studio, and OpenRouter all implement) covering
the operations the autonomous agents need:

- **Chat**: send a system prompt and the conversation history (user and
  assistant turns), get the model's reply (`Chat`).
- **Structured JSON**: ask for a single JSON object and have the reply
  parsed into a Go value (`ChatJSON`) — the mode ticket generation and
  the implementation agent's context protocol use for reliable parsing,
  with fenced or prose-wrapped replies still parsed. The client has no
  native tool calling: the implementation agent's tools are structured
  JSON requests the workflow executes as activities (see the context
  protocol above).

Authentication is the provider API key (`Authorization: Bearer`); the
worker is configured through `LLM_BASE_URL`, `LLM_API_KEY`, and
`LLM_MODEL` (or `-llm-base-url` / `-llm-api-key` / `-llm-model`),
defaulting to the Mistral API. LLM calls belong in activities, never in
workflow bodies; `llm.Fake` is an in-memory `Client` (scripted
responses, recorded conversations) so activity tests run without any
real API calls.

The client retries transient failures itself — rate limits (429) and
5xx responses and transport errors, with exponential backoff and the
provider's `Retry-After` honored up to 30s; longer provider-asked
pauses and non-transient errors (4xx) fail the call, leaving retries to
the activity's Temporal retry policy. Every completion logs its token
usage (`model`, `input_tokens`, `output_tokens`) for cost tracking.

## Architecture

```
Webhook ──► cmd/listener ──► Temporal ──► cmd/worker
                │                              │
                │  receives webhooks,          │  pure Temporal worker:
                │  verifies + dedupes,         │  polls task queues,
                │  starts workflows            │  executes workflows/activities
                ▼                              ▼
         internal/server                internal/worker
         internal/source/webhook        (runner: one Temporal worker
         internal/event                  per template)
         internal/config                internal/provider
         internal/worker/bridge         internal/llm
         (event bridge: events
          → workflow starts)
         internal/worker/starter
         (workflow starts by
          type name)
```

```
cmd/listener            listener entry point: config, Temporal starter,
                        event bridge, logging consumer, HTTP server, lifecycle
cmd/worker              worker entry point: config, Temporal workers, lifecycle
cmd/install             installer entry point: cobra command, config, provider
                        client factory
internal/installer      interactive onboarding over injectable streams: prompt
                        flow (provider, repository, access token), webhook
                        creation with a generated secret, watched-config write
internal/config         flag + env configuration (listener, worker, installer)
internal/configstore    declarative config store for watched repos: Store interface,
                        File (YAML/JSON config file, per-repo webhook secrets),
                        Static (in-memory); the seam a K8s operator/CRD plugs into
internal/event          provider-agnostic event model + dispatcher (subscribers)
internal/source         EventSource abstraction (Start → routes + dispatcher)
internal/source/webhook the webhook event source: route, per-repo auth via the
                        config store, dedupe, dispatch
  └─ forgejo.go         Forgejo/Gitea provider adapter: HMAC-SHA256 verification,
                        push + issue-comment + pull-request-review parsing
internal/server         wires sources, mux, HTTP server, graceful shutdown
internal/provider      Forgejo/Gitea repository API client behind the Client
                        interface (fetch files, list directories, create
                        branches, commit file changes, open merge requests,
                        read/write MR comments); in-memory Fake for tests
internal/llm           OpenAI-compatible LLM chat completions client behind
                        the Client interface (system prompt + history chat,
                        structured JSON mode, retry with backoff, token
                        usage logging); in-memory Fake for activity tests
internal/worker         Temporal execution layer: template registry, starter
                        (workflow starts by type name, used by the listener),
                        runner (one Temporal worker per template, used by the
                        worker), event bridge (events → workflow starts)
  └─ userstoryreview    first agent template: userStoryReviewWorkflow
                        (TASK-2 refinement agent) + commit trigger + MR
                        comment loop (TASK-11, inline review comments TASK-17,
                        implementation draft hand-offs TASK-30)
  └─ backlog             shared routing: classifies a commit's backlog
                        files as task or user story (frontmatter), one
                        decision both agents route through
  └─ taskimplementation  second agent template: taskImplementationWorkflow
                        (TASK-3 implementation agent, TASK-19/23/24/26): a
                        commit that adds or modifies a backlog task is read,
                        the repository inspected (the model requests its own
                        context within bounded rounds and budget), the task
                        implemented with the LLM, the changes committed to an
                        implement/* branch, and the MR opened — a regular MR
                        when complete, a draft MR with a refiner hand-off
                        when partial
  └─ lifecycle          the durable, versioned state of one task
                        implementation: the State model and transition
                        matrix, the Postgres store (compare-and-swap plus
                        audit), the Goose migration set embedded in the
                        worker, adoption of merge requests that predate the
                        store, and the shared Temporal activities both agent
                        templates register
```

Detection goes through the pluggable `source.EventSource` abstraction: the
webhook receiver is the first source, and future sources (polling, message
queues) can be added by implementing `Start` and attaching to the same
dispatcher without reworking event dispatch. Provider adapters are a second,
independent axis: any Forgejo-compatible provider is one adapter away.
Agent execution is a third: any agent is one template away, running its
own workflows on its own task queue, started by the event kinds it declares.

The Forgejo adapter's payload handling is tested against fixtures captured
from a live Forgejo 16.0.3 instance (`internal/source/webhook/testdata`).

## Testing

```sh
cd src
go test ./...
```

Workflow and activity code is tested with the Temporal SDK's test
environment (in-process execution, no server needed). The worker's
server-facing behavior (connectivity, registration, event-to-workflow
end-to-end, graceful drain) is verified against a running dev server.
