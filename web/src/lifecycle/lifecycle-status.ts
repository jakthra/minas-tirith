/**
 * How a lifecycle status is presented to an operator.
 *
 * The lifecycle model lives in `src/internal/worker/lifecycle`; the web app
 * only reads its rows. A status this UI does not know yet is still shown —
 * as an unknown status — rather than treated as an error, so a newer worker
 * never breaks an older page.
 */

/** The visual grouping a status belongs to. */
import type { LifecycleImplementation } from './lifecycle-state.service.js';

export type LifecycleTone = 'attention' | 'active' | 'complete' | 'idle' | 'unknown';

/** Statuses that need an operator decision. */
const ATTENTION_STATUSES = new Set(['awaiting_user', 'terminal_failure']);

/** Statuses with work in flight that needs no operator action yet. */
const ACTIVE_STATUSES = new Set([
  'implementation_started',
  'awaiting_refiner',
  'refiner_answer_recorded',
  'implementation_resumed',
]);

const STATUS_LABELS: Record<string, string> = {
  implementation_started: 'Implementation started',
  awaiting_refiner: 'Awaiting refiner',
  awaiting_user: 'Awaiting user',
  refiner_answer_recorded: 'Refiner answer recorded',
  implementation_resumed: 'Implementation resumed',
  ready_for_review: 'Ready for review',
  terminal_failure: 'Terminal failure',
};

/** A human-readable label for a lifecycle status, known or not. */
export function statusLabel(status: string): string {
  return STATUS_LABELS[status] ?? status;
}

/** The visual grouping of one lifecycle status. */
export function statusTone(status: string): LifecycleTone {
  if (ATTENTION_STATUSES.has(status)) {
    return 'attention';
  }
  if (ACTIVE_STATUSES.has(status)) {
    return 'active';
  }
  if (status === 'ready_for_review') {
    return 'complete';
  }
  return 'unknown';
}

/** The visual grouping of a repository from its per-status counts. */
export function summaryTone(counts: Record<string, number>): LifecycleTone {
  const statuses = Object.keys(counts).filter((status) => counts[status] > 0);
  if (statuses.length === 0) {
    return 'idle';
  }
  if (statuses.some((status) => ATTENTION_STATUSES.has(status))) {
    return 'attention';
  }
  if (statuses.some((status) => ACTIVE_STATUSES.has(status))) {
    return 'active';
  }
  if (statuses.every((status) => status === 'ready_for_review')) {
    return 'complete';
  }
  return 'unknown';
}

/** Statuses in life-cycle order, used by per-status summaries. */
const STATUS_ORDER = [
  'awaiting_user',
  'terminal_failure',
  'implementation_started',
  'awaiting_refiner',
  'refiner_answer_recorded',
  'implementation_resumed',
  'ready_for_review',
];

/** One status and how many implementations are in it. */
export interface StatusCount {
  status: string;
  label: string;
  tone: LifecycleTone;
  count: number;
}

/**
 * Lists the non-zero counts of a repository: attention statuses first, then
 * work in flight, then complete, then any status this UI does not know.
 */
export function statusSummary(counts: Record<string, number>): StatusCount[] {
  const present = Object.keys(counts).filter((status) => counts[status] > 0);
  present.sort((a, b) => {
    const ia = STATUS_ORDER.indexOf(a);
    const ib = STATUS_ORDER.indexOf(b);
    if (ia !== -1 && ib !== -1) {
      return ia - ib;
    }
    if (ia !== -1) {
      return -1;
    }
    if (ib !== -1) {
      return 1;
    }
    return a.localeCompare(b);
  });
  return present.map((status) => ({
    status,
    label: statusLabel(status),
    tone: statusTone(status),
    count: counts[status] ?? 0,
  }));
}

/** A short at-a-glance badge: tone plus text. */
export interface LifecycleBadge {
  tone: LifecycleTone;
  label: string;
}

/** Builds the sidebar/list badge from a repository's status counts. */
export function summaryBadge(counts: Record<string, number>): LifecycleBadge {
  const tone = summaryTone(counts);
  const attention = countOf(counts, ATTENTION_STATUSES);
  const active = countOf(counts, ACTIVE_STATUSES);
  const complete = counts.ready_for_review ?? 0;

  switch (tone) {
    case 'attention':
      return { tone, label: `${attention} ${attention === 1 ? 'needs' : 'need'} attention` };
    case 'active':
      return { tone, label: `${active} active` };
    case 'complete':
      return { tone, label: `${complete} ready` };
    case 'idle':
      return { tone, label: 'idle' };
    default:
      return { tone, label: 'unknown' };
  }
}

function countOf(counts: Record<string, number>, statuses: Set<string>): number {
  let total = 0;
  for (const status of statuses) {
    total += counts[status] ?? 0;
  }
  return total;
}

/** One implementation ready for the repository view. */
export interface ImplementationView {
  taskId: string;
  implementBranch: string;
  status: string;
  statusLabel: string;
  tone: LifecycleTone;
  mrNumber: number | null;
  mrUrl: string | null;
  handOffRound: number;
  updatedAt: Date;
  updatedLabel: string;
  /** Only set for terminal_failure; null otherwise. */
  failureReason: string | null;
}

/** Reduces a lifecycle row to the fields the page renders. */
export function presentImplementation(
  implementation: LifecycleImplementation,
  now: Date = new Date(),
): ImplementationView {
  return {
    taskId: implementation.taskId,
    implementBranch: implementation.implementBranch,
    status: implementation.status,
    statusLabel: statusLabel(implementation.status),
    tone: statusTone(implementation.status),
    mrNumber: implementation.mrNumber,
    mrUrl: implementation.mrUrl,
    handOffRound: implementation.handOffRound,
    updatedAt: implementation.updatedAt,
    updatedLabel: relativeTime(implementation.updatedAt, now),
    failureReason:
      implementation.status === 'terminal_failure' ? implementation.failureReason : null,
  };
}

/** A short relative time label for a lifecycle update. */
export function relativeTime(date: Date, now: Date = new Date()): string {
  const seconds = Math.max(0, Math.floor((now.getTime() - date.getTime()) / 1000));
  if (seconds < 60) {
    return 'just now';
  }
  const minutes = Math.floor(seconds / 60);
  if (minutes < 60) {
    return `${minutes} ${plural(minutes, 'minute')} ago`;
  }
  const hours = Math.floor(minutes / 60);
  if (hours < 24) {
    return `${hours} ${plural(hours, 'hour')} ago`;
  }
  const days = Math.floor(hours / 24);
  if (days < 30) {
    return `${days} ${plural(days, 'day')} ago`;
  }
  return `on ${date.toISOString().slice(0, 10)}`;
}

function plural(count: number, unit: string): string {
  return count === 1 ? unit : `${unit}s`;
}
