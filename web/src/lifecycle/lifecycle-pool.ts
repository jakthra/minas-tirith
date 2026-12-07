import pg from 'pg';

/** Injection token for the read-only lifecycle database queryable. */
export const LIFECYCLE_POOL = Symbol('LIFECYCLE_POOL');

/**
 * The one database capability the web app has: parameterized reads.
 *
 * There is no insert, update, or migration method here, so no part of the
 * web app can write lifecycle state.
 */
export interface LifecycleQueryable {
  query(text: string, values?: unknown[]): Promise<{ rows: unknown[] }>;
}

/** A queryable that may also be closed when the app shuts down. */
export interface LifecyclePool extends LifecycleQueryable {
  end(): Promise<void>;
}

/**
 * Opens the read-only connection pool for lifecycle state.
 *
 * Connections are opened lazily on the first query, so a database outage is
 * a page state rather than a startup failure. The short timeouts keep a
 * page from hanging when the database is unreachable.
 */
export function createLifecyclePool(dsn: string): LifecyclePool {
  const pool = new pg.Pool({
    connectionString: dsn,
    max: 4,
    connectionTimeoutMillis: 2000,
    idleTimeoutMillis: 30_000,
    query_timeout: 3000,
  });
  // An idle client can fail after a successful query; without a listener
  // that event would crash the process. The next query reports the outage
  // through the unavailable page state instead.
  pool.on('error', () => undefined);
  return pool;
}
