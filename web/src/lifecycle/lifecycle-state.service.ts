import { Inject, Injectable, Logger, type OnModuleDestroy } from '@nestjs/common';
import { LIFECYCLE_POOL, type LifecycleQueryable } from './lifecycle-pool.js';

/**
 * Read-only lifecycle state from the worker's Postgres database.
 *
 * The lifecycle model and its writes live in `src/internal/worker/lifecycle`;
 * this service reads display-safe columns and nothing else. Every read maps a
 * database failure to an explicit unavailable result, so a page can render
 * without the database and no request handler ever sees a 500.
 */

/** One repository's aggregate, keyed by the watched project. */
export interface RepositorySummary {
  /** The watched project (the webhook route segment), e.g. BeanieGenie. */
  project: string;
  /** Count per lifecycle status, including statuses this UI does not know. */
  counts: Record<string, number>;
  /** Total implementations in the repository. */
  total: number;
  /** The most recent update across its implementations. */
  lastUpdatedAt: Date | null;
}

/** One task implementation, reduced to what an operator page may show. */
export interface LifecycleImplementation {
  taskId: string;
  implementBranch: string;
  status: string;
  mrNumber: number | null;
  mrUrl: string | null;
  handOffRound: number;
  updatedAt: Date;
  failureReason: string | null;
}

/** The database is unreachable; callers render a state-unavailable page. */
export interface LifecycleUnavailable {
  status: 'unavailable';
  message: string;
}

export type SummariesResult =
  | { status: 'ok'; summaries: RepositorySummary[] }
  | LifecycleUnavailable;

export type ImplementationsResult =
  | { status: 'ok'; implementations: LifecycleImplementation[] }
  | LifecycleUnavailable;

interface SummaryRow {
  repository: string;
  status: string;
  count: number;
  last_updated_at: Date | string;
}

interface ImplementationRow {
  task_id: string;
  implement_branch: string;
  status: string;
  mr_number: number | string | null;
  mr_url: string | null;
  handoff_round: number;
  updated_at: Date | string;
  failure_reason: string | null;
}

/**
 * Matches watched projects (the route segment, e.g. BeanieGenie) to the
 * provider's full repository name (e.g. root/BeanieGenie). The project is the
 * repository name's last path segment.
 *
 * The summary binds the whole watched-project list, so it must compare with
 * `ANY($1)`; `= $1` would compare the text column to the array's literal
 * representation and never match.
 */
const PROJECT_MATCH_ANY = `regexp_replace(repository, '^.*/', '') = ANY($1)`;

/** Matches one watched project, bound as a scalar parameter. */
const PROJECT_MATCH = `regexp_replace(repository, '^.*/', '') = $1`;

@Injectable()
export class LifecycleStateService implements OnModuleDestroy {
  private readonly logger = new Logger(LifecycleStateService.name);

  constructor(
    @Inject(LIFECYCLE_POOL) private readonly pool: LifecycleQueryable,
  ) {}

  /** Closes the app-owned pool; a test double may not have one. */
  async onModuleDestroy(): Promise<void> {
    const pool = this.pool as LifecycleQueryable & { end?: () => Promise<void> };
    if (typeof pool.end === 'function') {
      await pool.end();
    }
  }

  /**
   * One aggregate per watched project: a count per lifecycle status and the
   * latest update. Projects with no implementations are returned empty, so
   * every watched repository still has a row.
   */
  async summaries(projects: string[]): Promise<SummariesResult> {
    if (projects.length === 0) {
      return { status: 'ok', summaries: [] };
    }

    let rows: SummaryRow[];
    try {
      const result = await this.pool.query(
        `SELECT repository, status, COUNT(*)::int AS count, MAX(updated_at) AS last_updated_at
           FROM implementations
          WHERE ${PROJECT_MATCH_ANY}
          GROUP BY repository, status`,
        [projects],
      );
      rows = result.rows as SummaryRow[];
    } catch (error) {
      return this.unavailable('read lifecycle summaries', error);
    }

    const byProject = new Map<string, RepositorySummary>();
    for (const project of projects) {
      byProject.set(project, { project, counts: {}, total: 0, lastUpdatedAt: null });
    }

    for (const row of rows) {
      const summary = byProject.get(lastSegment(row.repository));
      if (!summary) {
        // The query only asks for watched projects; ignore anything else
        // defensively rather than surfacing an unwatched repository.
        continue;
      }
      summary.counts[row.status] = (summary.counts[row.status] ?? 0) + row.count;
      summary.total += row.count;
      const updatedAt = asDate(row.last_updated_at);
      if (updatedAt && (!summary.lastUpdatedAt || updatedAt > summary.lastUpdatedAt)) {
        summary.lastUpdatedAt = updatedAt;
      }
    }

    return { status: 'ok', summaries: projects.map((project) => byProject.get(project)!) };
  }

  /**
   * One repository's task implementations, newest activity first, matched by
   * watched project. Only explicit display-safe columns are selected.
   */
  async implementations(project: string): Promise<ImplementationsResult> {
    let rows: ImplementationRow[];
    try {
      const result = await this.pool.query(
        `SELECT task_id, implement_branch, status,
                mr_number, mr_url, handoff_round, updated_at, failure_reason
           FROM implementations
          WHERE ${PROJECT_MATCH}
          ORDER BY updated_at DESC, implement_branch`,
        [project],
      );
      rows = result.rows as ImplementationRow[];
    } catch (error) {
      return this.unavailable(`read implementations for ${project}`, error);
    }

    return {
      status: 'ok',
      implementations: rows.map((row) => ({
        taskId: row.task_id,
        implementBranch: row.implement_branch,
        status: row.status,
        mrNumber: row.mr_number === null ? null : Number(row.mr_number),
        mrUrl: row.mr_url,
        handOffRound: row.handoff_round,
        updatedAt: asDate(row.updated_at) ?? new Date(0),
        failureReason: row.failure_reason,
      })),
    };
  }

  private unavailable(action: string, error: unknown): LifecycleUnavailable {
    // The driver's message can name hosts and connection details; log it for
    // operators but keep the page-facing message generic.
    this.logger.warn(`Could not ${action}: ${error instanceof Error ? error.message : String(error)}`);
    return {
      status: 'unavailable',
      message: 'The lifecycle work state is unavailable because the database could not be reached.',
    };
  }
}

/** The last path segment of a provider repository name. */
function lastSegment(repository: string): string {
  const slash = repository.lastIndexOf('/');
  return slash === -1 ? repository : repository.slice(slash + 1);
}

/** Normalizes a Postgres timestamp to a Date. */
function asDate(value: Date | string): Date | null {
  if (value instanceof Date) {
    return value;
  }
  const parsed = new Date(value);
  return Number.isNaN(parsed.getTime()) ? null : parsed;
}
