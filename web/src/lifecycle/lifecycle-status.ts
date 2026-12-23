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

/** A position in the implementation cycle, in the order work passes through it. */
type CycleStageKey = 'implementation' | 'refiner' | 'review';

interface StatusDefinition {
  label: string;
  tone: LifecycleTone;
  /** Per-status summary ordering; lower comes first. */
  order: number;
  /** The cycle stage the status sits in, or null for an out-of-band outcome. */
  stage: CycleStageKey | null;
}

/**
 * The one status model every view derives from. Labels, tones, aggregate
 * ordering, and cycle progress all read this table, so the sidebar, the
 * watched list, and the repository page cannot disagree.
 */
const STATUS_DEFINITIONS: Record<string, StatusDefinition> = {
  awaiting_user: {
    label: 'Awaiting user',
    tone: 'attention',
    order: 0,
    stage: 'refiner',
  },
  terminal_failure: {
    label: 'Terminal failure',
    tone: 'attention',
    order: 1,
    stage: null,
  },
  implementation_started: {
    label: 'Implementation started',
    tone: 'active',
    order: 2,
    stage: 'implementation',
  },
  awaiting_refiner: {
    label: 'Awaiting refiner',
    tone: 'active',
    order: 3,
    stage: 'refiner',
  },
  refiner_answer_recorded: {
    label: 'Refiner answer recorded',
    tone: 'active',
    order: 4,
    stage: 'refiner',
  },
  implementation_resumed: {
    label: 'Implementation resumed',
    tone: 'active',
    order: 5,
    stage: 'refiner',
  },
  ready_for_review: {
    label: 'Ready for review',
    tone: 'complete',
    order: 6,
    stage: 'review',
  },
};

/** A human-readable label for a lifecycle status, known or not. */
export function statusLabel(status: string): string {
  return STATUS_DEFINITIONS[status]?.label ?? status;
}

/** The visual grouping of one lifecycle status. */
export function statusTone(status: string): LifecycleTone {
  return STATUS_DEFINITIONS[status]?.tone ?? 'unknown';
}

/**
 * The five states a task shows on the repository page, from left to
 * right along the pipeline. The lifecycle statuses fold into the first
 * two; merged and released come from the provider, never from the
 * lifecycle store.
 */
export type TaskState = 'not-started' | 'implementing' | 'implemented' | 'merged' | 'released';

/** The one name each task state carries in the UI and the docs. */
export const TASK_STATE_LABELS: Record<TaskState, string> = {
  'not-started': 'Not started',
  implementing: 'Implementing',
  implemented: 'Implemented',
  merged: 'Merged',
  released: 'Released',
};

/** The lifecycle-backed task state of one implementation. */
export interface TaskStateMapping {
  /** Implementing while the agent works, implemented when its MR is ready. */
  state: Extract<TaskState, 'implementing' | 'implemented'>;
  /** True when the lifecycle status is one this UI does not know. */
  unknown: boolean;
}

/**
 * The lifecycle status → task state table. Every lifecycle status the
 * worker can record is listed; a status this table does not know yet
 * shows as implementing with an unknown detail rather than disappearing
 * from the page.
 */
const TASK_STATE_BY_STATUS: Record<string, TaskStateMapping['state']> = {
  implementation_started: 'implementing',
  awaiting_refiner: 'implementing',
  awaiting_user: 'implementing',
  refiner_answer_recorded: 'implementing',
  implementation_resumed: 'implementing',
  terminal_failure: 'implementing',
  ready_for_review: 'implemented',
};

/** Maps one lifecycle status onto the task state the page shows. */
export function taskStateForStatus(status: string): TaskStateMapping {
  const state = TASK_STATE_BY_STATUS[status];
  if (state === undefined) {
    return { state: 'implementing', unknown: true };
  }
  return { state, unknown: false };
}

/** The visual grouping of a repository from its per-status counts. */
export function summaryTone(counts: Record<string, number>): LifecycleTone {
  const statuses = presentStatuses(counts);
  if (statuses.length === 0) {
    return 'idle';
  }
  const tones = statuses.map(statusTone);
  if (tones.includes('attention')) {
    return 'attention';
  }
  if (tones.includes('active')) {
    return 'active';
  }
  if (tones.every((tone) => tone === 'complete')) {
    return 'complete';
  }
  return 'unknown';
}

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
  const present = presentStatuses(counts);
  present.sort((a, b) => {
    const ia = STATUS_DEFINITIONS[a]?.order;
    const ib = STATUS_DEFINITIONS[b]?.order;
    if (ia !== undefined && ib !== undefined) {
      return ia - ib;
    }
    if (ia !== undefined) {
      return -1;
    }
    if (ib !== undefined) {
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

/** Builds the sidebar/list badge from a repository's status counts. */export function summaryBadge(counts: Record<string, number>): LifecycleBadge {
  const tone = summaryTone(counts);
  const attention = countOfTone(counts, 'attention');
  const active = countOfTone(counts, 'active');
  const complete = countOfTone(counts, 'complete');

  switch (tone) {
    case 'attention':
      return { tone, label: `${attention} ${attention === 1 ? 'needs' : 'need'} attention` };
    case 'active':
      return { tone, label: `${active} active` };
    case 'complete':
      return { tone, label: `${complete} implemented` };
    case 'idle':
      return { tone, label: 'idle' };
    default:
      return { tone, label: 'unknown' };
  }
}

function presentStatuses(counts: Record<string, number>): string[] {
  return Object.keys(counts).filter((status) => counts[status] > 0);
}

function countOfTone(counts: Record<string, number>, tone: LifecycleTone): number {
  let total = 0;
  for (const status of presentStatuses(counts)) {
    if (statusTone(status) === tone) {
      total += counts[status] ?? 0;
    }
  }
  return total;
}

/** The hand-off rounds the cycle allows before it parks for a human. */
export const MAX_HAND_OFF_ROUNDS = 3;

/** How one stage of the cycle relates to the current status. */
export type CycleStageState = 'complete' | 'current' | 'upcoming';

/** One stage in the implementation cycle. */
export interface CycleStage {
  key: string;
  label: string;
  state: CycleStageState;
}

/** Progress through the implementation cycle, derived from one row. */
export interface CycleProgress {
  /** False when the UI does not know the status; no stage is claimed. */
  known: boolean;
  /** True for terminal_failure, which has no stage progress. */
  failed: boolean;
  /** Ordered stages; empty when progress cannot be derived. */
  stages: CycleStage[];
  /** What the state means and what happens next, or null. */
  detail: string | null;
  /** The current refiner hand-off round and its bound, when relevant. */
  handOff: { round: number; bound: number } | null;
}

/** Cycle stages in the order work passes through them. */
const CYCLE_STAGES: { key: CycleStageKey; label: string }[] = [
  { key: 'implementation', label: 'Implementation' },
  { key: 'refiner', label: 'Refiner hand-off' },
  { key: 'review', label: 'Ready for review' },
];

/**
 * Derives progress from the row's status and hand-off round only. Nothing is
 * inferred from branch names or merge-request prose, and an unknown status
 * claims no stage at all.
 */
export function cycleProgress(status: string, handOffRound: number): CycleProgress {
  const definition = STATUS_DEFINITIONS[status];
  const round = Math.max(0, Math.trunc(handOffRound));

  if (!definition) {
    return {
      known: false,
      failed: false,
      stages: [],
      detail: 'This lifecycle state is not known to this version of the UI, so progress cannot be shown.',
      handOff: null,
    };
  }

  if (status === 'terminal_failure') {
    return {
      known: true,
      failed: true,
      stages: [],
      detail: 'The implementation stopped on a non-retryable failure.',
      handOff: null,
    };
  }

  const current = CYCLE_STAGES.findIndex((stage) => stage.key === definition.stage);
  const done = status === 'ready_for_review';
  const stages: CycleStage[] = CYCLE_STAGES.map((stage, index) => ({
    key: stage.key,
    label: stage.label,
    state: done || index < current ? 'complete' : index === current ? 'current' : 'upcoming',
  }));

  const handOff = definition.stage === 'refiner' ? { round, bound: MAX_HAND_OFF_ROUNDS } : null;
  const detail = progressDetail(status, round);

  return { known: true, failed: false, stages, detail, handOff };
}

function progressDetail(status: string, round: number): string | null {
  switch (status) {
    case 'implementation_started':
      return 'Branch created; waiting for the implementation merge request.';
    case 'awaiting_refiner':
      return 'Waiting for the refiner to answer this hand-off round.';
    case 'refiner_answer_recorded':
      return 'Refiner answered; waiting for the resume run.';
    case 'implementation_resumed':
      return 'A resume run is acting on the recorded refiner answer.';
    case 'awaiting_user':
      return round >= MAX_HAND_OFF_ROUNDS
        ? 'A human decision is pending: the 3-round hand-off bound is spent. Answer on the merge request to re-enter the cycle.'
        : 'A human decision is pending: the refiner could not answer the hand-off. Answer on the merge request to re-enter the cycle.';
    case 'ready_for_review':
      return 'Cycle complete; ready for review.';
    default:
      return null;
  }
}

/** One implementation ready for the repository view. */
export interface ImplementationView {
  taskId: string;
  implementBranch: string;
  status: string;
  statusLabel: string;
  tone: LifecycleTone;
  progress: CycleProgress;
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
    progress: cycleProgress(implementation.status, implementation.handOffRound),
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
