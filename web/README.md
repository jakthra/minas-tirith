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
