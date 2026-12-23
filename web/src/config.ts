import { join } from 'node:path';

/** Injection token for the watched-repositories config file path. */
export const WATCHED_CONFIG_PATH = Symbol('WATCHED_CONFIG_PATH');

/** Injection token for the lifecycle Postgres connection string. */
export const POSTGRES_DSN = Symbol('POSTGRES_DSN');

/** Injection token for the listener base URL webhooks target. */
export const LISTENER_URL = Symbol('LISTENER_URL');

/** Injection token for the onboarding helper the add flow runs. */
export const ONBOARD_BIN = Symbol('ONBOARD_BIN');

/** The dev database started by `just postgres-up` (see src/.env.example). */
export const DEV_POSTGRES_DSN =
  'postgres://minas:minas@localhost:5432/minas_tirith?sslmode=disable';

/** The listener's local development base URL (`just run-listener`). */
export const DEV_LISTENER_URL = 'http://localhost:9797';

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

/**
 * Resolves the listener base URL webhook deliveries target:
 * `INSTALL_LISTENER_URL` when set, otherwise the local listener.
 */
export function listenerURL(): string {
  return process.env.INSTALL_LISTENER_URL ?? DEV_LISTENER_URL;
}

/**
 * Resolves the non-interactive onboarding helper: `ONBOARD_BIN` when set,
 * otherwise the binary `just build-onboard` writes to `web/bin/`.
 *
 * The fallback is resolved from this module's location, so it works from
 * both `web/src/` and the built `web/dist/` output.
 */
export function onboardBinPath(): string {
  return (
    process.env.ONBOARD_BIN ??
    join(import.meta.dirname, '..', 'bin', 'minas-tirith-onboard')
  );
}
