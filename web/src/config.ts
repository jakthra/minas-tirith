import { join } from 'node:path';

/** Injection token for the watched-repositories config file path. */
export const WATCHED_CONFIG_PATH = Symbol('WATCHED_CONFIG_PATH');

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
