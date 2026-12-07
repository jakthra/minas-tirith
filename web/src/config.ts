import { join } from 'node:path';

/** Injection token for the watched-repositories config file path. */
export const WATCHED_CONFIG_PATH = Symbol('WATCHED_CONFIG_PATH');

/** Injection token for the lifecycle Postgres connection string. */
export const POSTGRES_DSN = Symbol('POSTGRES_DSN');

/** The dev database started by `just postgres-up` (see src/.env.example). */
export const DEV_POSTGRES_DSN =
  'postgres://minas:minas@localhost:5432/minas_tirith?sslmode=disable';

/**
 * Resolves the watched-repositories config file: `WATCHED_CONFIG` when set,
 * otherwise the development config shipped with the listener in `src/`.
 *
 * The fallback is resolved from this module's location rather than the
 * working directory, so it works whether the app runs from `web/` (via
 * `npm run start`) or from the built `web/dist/` output.
 */
export function watchedConfigPath(): string {
  return (
    process.env.WATCHED_CONFIG ??
    join(import.meta.dirname, '..', '..', 'src', 'watched.yaml')
  );
}

/**
 * Resolves the lifecycle database connection string: `POSTGRES_DSN` when set,
 * otherwise the dev database the compose stack starts. The web app reads this
 * database; it never writes to it or runs migrations.
 */
export function postgresDsn(): string {
  return process.env.POSTGRES_DSN ?? DEV_POSTGRES_DSN;
}
