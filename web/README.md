# Minas Tirith Web UI

A small [NestJS](https://nestjs.com/) application that serves the operator UI
as server-rendered HTML. It is not an SPA: Nest renders the pages and ships
their CSS from `public/`.

The first page is **Watched repositories**. It reads the same declarative
watched-repositories config as the listener and lists every project the
listener accepts webhooks for. The page also adds repositories: the add form
runs the bundled non-interactive onboarding helper, which creates the Forgejo
webhook and writes the config entry.

## Run locally

```sh
cd web
npm install
npm run start
```

Open <http://localhost:3001>. Set `PORT` to listen elsewhere.

The add form calls the onboarding helper at `web/bin/minas-tirith-onboard`. Build
it from the repository root before starting the page:

```sh
just build-onboard
```

`just run-web` builds it first. Set `ONBOARD_BIN` to use a helper built or
installed elsewhere.

The page reads the watched-repositories config from `WATCHED_CONFIG` when it
is set. Otherwise it falls back to the repository's development config at
`../src/watched.yaml`, resolved from this app's location rather than the
working directory. Point `WATCHED_CONFIG` at your deployment's file to view
another set of repositories:

```sh
WATCHED_CONFIG=/path/to/watched.yaml npm run start
```

The config file has the shape the listener's `internal/configstore` reads:

```yaml
repos:
  - project: BeanieGenie
    secret: webhook-secret
    token: optional-access-token
```

The page shows project names and repository links only. Webhook secrets and
access tokens are kept out of the page's data model and are never rendered.

An empty config shows an empty state, and a missing or unparsable config shows
an error state instead of crashing the page.

## Add a repository

The **Add a repository** form collects the provider (Forgejo), a repository as
`owner/name` or a Forgejo repository URL, the Forgejo base URL, and a
per-repository access token. The token is a masked password field and is never
re-rendered after submit.

On submit the web server writes one JSON request to the helper's stdin — one
JSON result comes back on stdout — and the helper reuses the Go installer's
onboarding path: it generates the webhook secret, creates the provider webhook
targeting the listener, then writes the watched config entry atomically.
Duplicate projects and repository URLs are rejected before either side effect.
Adds are serialized in the web process, so two submissions cannot create
duplicate webhooks.

Where deliveries go is `INSTALL_LISTENER_URL` (default
`http://localhost:9797`); the listener may run on another host that reads the
same watched config. The added repository appears in the list immediately, but
the listener reads the watched config at startup: restart or reload it to accept
the new repository's deliveries.

A provider or config failure leaves the existing watched config unchanged and
re-renders the page with a readable message. An already-watched repository shows
a clear result instead of a duplicate entry or webhook. The token and webhook
secret never reach a rendered page, a response, or a log.

## Lifecycle work state

The UI also reads the agents' lifecycle state — the `implementations` table
the worker owns (`src/internal/worker/lifecycle`) — from the same Postgres
database. It is read-only: the web app selects display-safe columns, never
writes, and never runs migrations.

Set `POSTGRES_DSN` to point at that database. When it is unset, the app uses
the development database that `just postgres-up` starts:

```sh
POSTGRES_DSN='postgres://minas:minas@localhost:5432/minas_tirith?sslmode=disable' npm run start
```

When the database is unreachable, every page still renders: watched
repositories come from the config, and their work state shows as
unavailable. The web app never fails a page because Postgres is down.

The sidebar lists every watched repository with an at-a-glance badge (work
that needs attention, active work, implemented, or idle) and links to
`/repositories/<project>`. That page tells the repository's work story by
story: each story on the default branch heads a section, the tasks refined
from it are grouped under it, and each task carries one state —
**Not started**, **Implementing**, **Implemented**, **Merged**, or
**Released**. A story's section also carries a one-line progress summary and
per-state counts, so an operator sees where it stands without cross-reading
pages. A story with no refined tasks says **Not refined yet**.

The states come from three sources and one precedence rule
(**Released > Merged > Implemented > Implementing > Not started**):

| State | Means | Backing data |
| --- | --- | --- |
| Not started | No implementation attempt yet | No lifecycle row for the task |
| Implementing | The implementation agent is working on it | Lifecycle row in `implementation_started`, `awaiting_refiner`, `awaiting_user`, `refiner_answer_recorded`, `implementation_resumed`, or `terminal_failure` |
| Implemented | The implementation merge request is ready for review | Lifecycle row `ready_for_review` |
| Merged | Accepted into the default branch | Provider reports the merge request merged |
| Released | Shipped in a release | A published, non-draft release cut from the merge's base branch after the merge |

Implementing and Implemented rows keep the lifecycle detail nested under the
task: status label, cycle progress, hand-off round, merge request, failure
reason, and a pending human decision. Merged and Released rows show the merge
time and the covering release instead.

Tasks whose story is not on the default branch (older tasks without a story
link, or a story still on a refinement merge request) appear under **Tasks
without a story**. Lifecycle rows whose task file no longer exists appear
under **Work without a task file**; no work is hidden. An unwatched project
is a not-found page; its lifecycle rows are never shown. When the provider or
the database cannot be read, the page renders one readable unavailable
state instead of failing.

The page follows the vocabulary in [../spec/ontology.md](../spec/ontology.md):
stories are refined into tasks, a task is implemented into a merge request,
and merged and released are downstream outcomes.

## Repository backlog and outcomes

The story page reads the watched repository itself from its provider — not
the lifecycle database — so a story is visible from the moment it is
committed, before any implementation work starts:

- **Stories** are the items on the repository's default branch whose
  frontmatter `type` is not `task`, identified exactly as the Go agents
  classify them (`src/internal/worker/backlog`): `type: task` is a task,
  anything else is a story.
- **Tasks** are the default-branch items with `type: task`, plus the tasks an
  open refinement merge request (a `refine/*` branch) proposes. A proposed
  task is labeled with the merge request it comes from.
- Each refined task records the story it was refined from in its
  `parent_task_id` frontmatter (the Backlog.md parent field). The grouping
  therefore survives the refinement merge request merging; the refinement
  agent writes the field when it commits the task files, and a later
  refinement-comment rewrite cannot change or drop it.
- **Merged** comes from `GET repos/{repo}/pulls/{number}`: only the provider's
  `merged` flag counts, never a lifecycle status or an open merge request. A
  merge request the provider no longer has (404) is a stale lifecycle row, not
  a page failure.
- **Released** comes from the repository's releases. A merged task is released
  when a published, non-draft release targets the merge request's base branch
  (an empty target means the default branch) and was published after the
  merge. This assumes releases are cut from that branch's history without
  rewrites. The page reads the provider's 50 newest releases (its maximum page
  size), so a merge older than that window shows as merged, not released.

The read resolves the repository from the repository URL recorded on the
watched entry — the same URL the installer records, naming the Forgejo
(or Gitea) instance and the repository — and authenticates with the
entry's optional access token when one is present; public repositories
read without one. The token travels only in the request's Authorization
header: it never reaches a page, a response, or a log, and neither does
the webhook secret. A repository whose entry has no usable repository
URL shows a readable not-configured state, and an unreachable provider
or failed read shows a readable unavailable state — the page itself
never fails. The reads are read-only; the web app never writes to the
provider.

## Service status

The sidebar on every page shows whether the three services behind the UI are
running. The probes run when the page is rendered, and a failed probe becomes
a status state rather than a server error; reload the page to refresh them.

| Service | How it is observed |
| --- | --- |
| Listener | `GET /healthz` on the listener URL (`INSTALL_LISTENER_URL`, default `http://localhost:9797`), bounded to 2 seconds. An unreachable listener or a non-success response shows **Down**. |
| Database | A live `SELECT 1` on the lifecycle database. An unreachable database shows **Down**, and the rest of the page still renders. |
| Worker | The heartbeat the worker writes to the `service_heartbeats` table every 10 seconds. A heartbeat older than 30 seconds, or no heartbeat at all, shows **Down**; when the database is unreachable the worker shows **Unknown**. |

The worker applies the heartbeat table in the same Goose migration set it
already runs at startup. Start it with `just run-worker`, or run
`just postgres-migrate up` against the same database to make the row
available to a worker that is already running elsewhere.

## Test

```sh
cd web
npm test
```

The suite covers reading the config (including empty, missing, unparsable, and
invalid files), the rendered page states, the story-progress join (tasks in
every state, state precedence, stories without refined tasks, unlinked and
lifecycle-only groups), reading the repository backlog and outcomes from the
provider (parent links, refinement merge requests, merge and release state,
empty and failing reads), adding a repository (success, validation errors,
provider failure, duplicate handling, helper timeouts), and the guarantee that
secrets and tokens never reach a response.

Useful scripts:

| Command | Purpose |
| --- | --- |
| `npm run start` | Run the UI on `http://localhost:3001` |
| `npm run start:dev` | Run with file watching |
| `npm run build` | Compile to `dist/` |
| `npm run start:prod` | Run the compiled build |
| `npm test` | Run the test suite |
| `npm run lint` | Lint the TypeScript sources |
