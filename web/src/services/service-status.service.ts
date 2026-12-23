import { Inject, Injectable, Logger } from '@nestjs/common';
import { LISTENER_URL } from '../config.js';
import {
  LIFECYCLE_POOL,
  type LifecycleQueryable,
} from '../lifecycle/lifecycle-pool.js';
import { relativeTime } from '../lifecycle/lifecycle-status.js';

/**
 * Service status for the operator UI.
 *
 * The three services are observed the only way the web app can observe them:
 * the listener through its health endpoint, the database through a live
 * read, and the worker through the heartbeat it writes to the database. Every
 * probe is bounded and isolated, so an unreachable service becomes a status
 * state instead of a failed page.
 */

/** The state a probe can establish for a service. */
export type ServiceState = 'up' | 'down' | 'unknown';

/** One service as the sidebar presents it. */
export interface ServiceStatus {
  key: 'listener' | 'worker' | 'database';
  label: string;
  state: ServiceState;
  /** A short explanation shown beside the state, or null when obvious. */
  detail: string | null;
}

/** How long the listener health check may take before it counts as down. */
export const LISTENER_PROBE_TIMEOUT_MS = 2_000;

/**
 * How old a worker heartbeat may be before the worker counts as down. It is
 * three times the worker's 10-second heartbeat interval, so a single missed
 * write does not flap the status.
 */
export const WORKER_HEARTBEAT_STALE_AFTER_MS = 30_000;

/** The service name the worker writes to service_heartbeats. */
export const WORKER_SERVICE = 'worker';

interface HeartbeatRow {
  updated_at: Date | string;
}

@Injectable()
export class ServiceStatusService {
  private readonly logger = new Logger(ServiceStatusService.name);

  constructor(
    @Inject(LISTENER_URL) private readonly listenerUrl: string,
    @Inject(LIFECYCLE_POOL) private readonly pool: LifecycleQueryable,
  ) {}

  /** Probes every service. Never throws; a failed probe is a status. */
  async snapshot(now: Date = new Date()): Promise<ServiceStatus[]> {
    const [listener, database] = await Promise.all([
      this.listenerStatus(),
      this.databaseAndWorkerStatus(now),
    ]);
    return [listener, database.worker, database.database];
  }

  private async listenerStatus(): Promise<ServiceStatus> {
    const base: ServiceStatus = {
      key: 'listener',
      label: 'Listener',
      state: 'down',
      detail: null,
    };

    let url: URL;
    try {
      url = new URL('/healthz', this.listenerUrl);
    } catch {
      return { ...base, detail: 'The listener URL is invalid.' };
    }

    try {
      const response = await fetch(url, {
        signal: AbortSignal.timeout(LISTENER_PROBE_TIMEOUT_MS),
      });
      if (!response.ok) {
        return {
          ...base,
          detail: `The health check returned HTTP ${response.status}.`,
        };
      }
      // The body is irrelevant; cancel it so the connection is released.
      await response.body?.cancel().catch(() => undefined);
      return { ...base, state: 'up' };
    } catch (error) {
      this.logger.warn(
        `Listener health check failed: ${
          error instanceof Error ? error.message : String(error)
        }`,
      );
      return { ...base, detail: 'The health check did not respond.' };
    }
  }

  /**
   * One database read establishes whether the database is up. The worker
   * heartbeat read follows only when it is, because without the database
   * there is no way to judge the worker.
   */
  private async databaseAndWorkerStatus(
    now: Date,
  ): Promise<{ database: ServiceStatus; worker: ServiceStatus }> {
    try {
      await this.pool.query('SELECT 1');
    } catch (error) {
      this.logger.warn(
        `Database status check failed: ${
          error instanceof Error ? error.message : String(error)
        }`,
      );
      return {
        database: {
          key: 'database',
          label: 'Database',
          state: 'down',
          detail: 'The database did not respond.',
        },
        worker: {
          key: 'worker',
          label: 'Worker',
          state: 'unknown',
          detail: 'Worker liveness cannot be read without the database.',
        },
      };
    }

    return {
      database: { key: 'database', label: 'Database', state: 'up', detail: null },
      worker: await this.workerStatus(now),
    };
  }

  private async workerStatus(now: Date): Promise<ServiceStatus> {
    const base: ServiceStatus = {
      key: 'worker',
      label: 'Worker',
      state: 'unknown',
      detail: null,
    };

    let rows: HeartbeatRow[];
    try {
      const result = await this.pool.query(
        'SELECT updated_at FROM service_heartbeats WHERE service = $1',
        [WORKER_SERVICE],
      );
      rows = result.rows as HeartbeatRow[];
    } catch (error) {
      this.logger.warn(
        `Worker heartbeat read failed: ${
          error instanceof Error ? error.message : String(error)
        }`,
      );
      return { ...base, detail: 'The worker heartbeat table is unavailable.' };
    }

    const row = rows[0];
    if (!row) {
      return { ...base, state: 'down', detail: 'No heartbeat recorded.' };
    }

    const updatedAt = asDate(row.updated_at);
    if (!updatedAt) {
      return { ...base, detail: 'The heartbeat has an unreadable timestamp.' };
    }

    const age = now.getTime() - updatedAt.getTime();
    if (age > WORKER_HEARTBEAT_STALE_AFTER_MS) {
      return {
        ...base,
        state: 'down',
        detail: `Last heartbeat ${relativeTime(updatedAt, now)}.`,
      };
    }

    return {
      ...base,
      state: 'up',
      detail: `Last heartbeat ${relativeTime(updatedAt, now)}.`,
    };
  }
}

/** Normalizes a Postgres timestamp to a Date. */
function asDate(value: Date | string): Date | null {
  if (value instanceof Date) {
    return value;
  }
  const parsed = new Date(value);
  return Number.isNaN(parsed.getTime()) ? null : parsed;
}
