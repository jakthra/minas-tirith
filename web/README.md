# Minas Tirith Web UI

A small [NestJS](https://nestjs.com/) application that serves the operator UI
as server-rendered HTML. It is not an SPA: Nest renders the pages and ships
their CSS from `public/`.

The first page is **Watched repositories**. It reads the same declarative
watched-repositories config as the listener and lists every project the
listener accepts webhooks for. The list is read-only.

## Run locally

```sh
cd web
npm install
npm run start
```

Open <http://localhost:3001>. Set `PORT` to listen elsewhere.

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

The page shows project names only. Webhook secrets and access tokens are kept
out of the data model and are never rendered; the page is read-only.

An empty config shows an empty state, and a missing or unparsable config shows
an error state instead of crashing the page.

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
that needs attention, active work, ready, or idle) and links to
`/repositories/<project>`. That page is split into Requirements, Tasks,
Implementation, Merged, and Released tabs. The Implementation tab is the
populated one: it lists the repository's task implementations, newest
activity first, with status, branch, merge request, hand-off round, last
update, and a failure reason when the cycle failed. The other tabs render
explicit empty states until their backing data is wired. An unwatched project
is a not-found page; its lifecycle rows are never shown.

The tabs follow the project vocabulary in
[../spec/ontology.md](../spec/ontology.md): requirements are the committed
stories, refinement turns them into tasks, implementation turns a task into a
merge request, and merged and released are downstream outcomes.

## Test

```sh
cd web
npm test
```

The suite covers reading the config (including empty, missing, unparsable, and
invalid files), the rendered page states, HTML escaping, and the guarantee that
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
