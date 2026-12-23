/**
 * The story-progress join: one story-centric view of a repository's work.
 *
 * The repository data comes from three places, joined here by backlog id:
 * stories and refined tasks from the repository's backlog (each task
 * names its story through `parent_task_id`), the agents' lifecycle rows
 * keyed by task id, and the provider's merge-request and release state
 * keyed by merge-request number. The join is pure so the page renders one
 * decided model and the tests can pin the precedence rules.
 *
 * Nothing is dropped: a task whose story is not on the default branch
 * lands in an explicit unlinked group, and a lifecycle row whose task
 * file no longer exists lands in a lifecycle-only group.
 */

import type { ImplementationView } from '../lifecycle/lifecycle-status.js';
import {
  TASK_STATE_LABELS,
  presentImplementation,
  relativeTime,
  taskStateForStatus,
  type TaskState,
} from '../lifecycle/lifecycle-status.js';
import type { LifecycleImplementation } from '../lifecycle/lifecycle-state.service.js';
import type {
  BacklogStory,
  BacklogTask,
  BacklogTaskSource,
  MergeOutcome,
  ProviderRelease,
} from './provider-backlog.service.js';

/** The state order tasks are tallied and summarized in. */
export const TASK_STATE_ORDER: TaskState[] = [
  'not-started',
  'implementing',
  'implemented',
  'merged',
  'released',
];

/** One state and how many tasks are in it. */
export interface TaskStateCount {
  state: TaskState;
  label: string;
  count: number;
}

/** One task as the story view shows it: its state and its supporting detail. */
export interface StoryTaskView {
  /** The task's backlog id, or null for a file without frontmatter. */
  id: string | null;
  title: string;
  /** The task file's page on the provider, when it has one. */
  url: string | null;
  /** The story id from the task's parent_task_id, or null. */
  parentId: string | null;
  state: TaskState;
  stateLabel: string;
  /** Where the task comes from; null for a lifecycle-only row. */
  source: BacklogTaskSource | null;
  /** Lifecycle detail for implementing and implemented tasks, else null. */
  lifecycle: ImplementationView | null;
  /** True when the lifecycle status is one this UI does not know. */
  unknownStatus: boolean;
  mrNumber: number | null;
  mrUrl: string | null;
  /** When the merge request merged and its relative label, else null. */
  mergedAt: Date | null;
  mergedLabel: string | null;
  /** The published release covering the merge, for released tasks. */
  release: ProviderRelease | null;
  /** The release's date as a relative label, for released tasks. */
  releasedLabel: string | null;
}

/** One story and the tasks refined from it. */
export interface StoryProgress {
  id: string | null;
  title: string;
  url: string | null;
  tasks: StoryTaskView[];
  /** Non-zero task counts, in pipeline order. */
  progress: TaskStateCount[];
  /** A one-line progress summary, or "Not refined yet". */
  summary: string;
  /** True when the story has no refined tasks yet. */
  notRefined: boolean;
}

/** The whole page model: stories, and the tasks no story holds. */
export interface StoryProgressView {
  stories: StoryProgress[];
  /** Tasks whose story is not on the default branch. */
  unlinked: StoryTaskView[];
  /** Lifecycle rows whose task file no longer exists. */
  lifecycleOnly: StoryTaskView[];
  /** Task counts per state across every group, in pipeline order. */
  totals: TaskStateCount[];
  totalTasks: number;
}

/** Everything the join reads. */
export interface StoryProgressInput {
  stories: BacklogStory[];
  tasks: BacklogTask[];
  implementations: LifecycleImplementation[];
  outcomes: MergeOutcome[];
  now: Date;
}

/**
 * Builds the story-progress view. Task state precedence is released >
 * merged > implemented > implementing > not started: a task's furthest
 * provider outcome wins over its lifecycle row, and a lifecycle row
 * without any task file still appears.
 */
export function buildStoryProgress(input: StoryProgressInput): StoryProgressView {
  const implementations = newestByTask(input.implementations);
  const outcomes = new Map(input.outcomes.map((outcome) => [outcome.mrNumber, outcome]));

  const taskViews = input.tasks.map((task) => {
    const key = taskKey(task.id);
    return taskView(task, key === null ? undefined : implementations.get(key), outcomes, input.now);
  });

  const tasksByStory = new Map<string, StoryTaskView[]>();
  for (const task of taskViews) {
    const storyKey = taskKey(task.parentId);
    if (storyKey === null) {
      continue;
    }
    const group = tasksByStory.get(storyKey);
    if (group) {
      group.push(task);
    } else {
      tasksByStory.set(storyKey, [task]);
    }
  }

  const storyIds = new Set(input.stories.map((story) => taskKey(story.id)).filter(isKey));
  const stories: StoryProgress[] = input.stories.map((story) => {
    const storyKey = taskKey(story.id);
    const tasks = storyKey === null ? [] : (tasksByStory.get(storyKey) ?? []);
    return storyProgress(story, tasks);
  });

  const unlinked = taskViews.filter((task) => {
    const storyKey = taskKey(task.parentId);
    return storyKey === null || !storyIds.has(storyKey);
  });

  const taskKeys = new Set(taskViews.map((task) => taskKey(task.id)).filter(isKey));
  const lifecycleOnly = [...implementations.values()]
    .filter((implementation) => !taskKeys.has(taskKey(implementation.taskId) ?? ''))
    .map((implementation) =>
      taskView(
        {
          id: implementation.taskId,
          title: implementation.taskId,
          url: null,
          parentId: null,
          source: null,
        },
        implementation,
        outcomes,
        input.now,
      ),
    );

  const everyTask = [...taskViews, ...lifecycleOnly];
  return {
    stories,
    unlinked,
    lifecycleOnly,
    totals: stateCounts(everyTask),
    totalTasks: everyTask.length,
  };
}

/** One task's display view, with its lifecycle row and provider outcome. */
function taskView(
  task: {
    id: string | null;
    title: string;
    url: string | null;
    parentId: string | null;
    source: BacklogTaskSource | null;
  },
  implementation: ImplementationView | undefined,
  outcomes: Map<number, MergeOutcome>,
  now: Date,
): StoryTaskView {
  const outcome =
    implementation && implementation.mrNumber !== null
      ? outcomes.get(implementation.mrNumber)
      : undefined;
  const mapping = implementation ? taskStateForStatus(implementation.status) : null;

  let state: TaskState = 'not-started';
  if (outcome?.release) {
    state = 'released';
  } else if (outcome?.merged) {
    state = 'merged';
  } else if (mapping) {
    state = mapping.state;
  }

  const mergedAt =
    state === 'merged' || state === 'released' ? (outcome?.mergedAt ?? null) : null;
  const release = state === 'released' ? (outcome?.release ?? null) : null;
  const lifecycle = state === 'implementing' || state === 'implemented' ? (implementation ?? null) : null;

  return {
    id: task.id,
    title: task.title,
    url: task.url,
    parentId: task.parentId,
    state,
    stateLabel: TASK_STATE_LABELS[state],
    source: task.source,
    lifecycle,
    unknownStatus: mapping?.unknown ?? false,
    mrNumber: implementation?.mrNumber ?? null,
    mrUrl: implementation?.mrUrl ?? outcome?.url ?? null,
    mergedAt,
    mergedLabel: mergedAt ? relativeTime(mergedAt, now) : null,
    release,
    releasedLabel: release ? relativeTime(release.publishedAt, now) : null,
  };
}

/** One story's grouping with its at-a-glance progress. */
function storyProgress(story: BacklogStory, tasks: StoryTaskView[]): StoryProgress {
  const counts = stateCounts(tasks);
  return {
    id: story.id,
    title: story.title,
    url: story.url,
    tasks,
    progress: counts.filter((count) => count.count > 0),
    summary: summaryLine(counts),
    notRefined: tasks.length === 0,
  };
}

/** Counts per state in pipeline order, including zero counts. */
function stateCounts(tasks: StoryTaskView[]): TaskStateCount[] {
  return TASK_STATE_ORDER.map((state) => ({
    state,
    label: TASK_STATE_LABELS[state],
    count: tasks.filter((task) => task.state === state).length,
  }));
}

/** A one-line story summary such as "1 implementing · 2 merged". */
function summaryLine(counts: TaskStateCount[]): string {
  const parts = counts
    .filter((count) => count.count > 0)
    .map((count) => `${count.count} ${count.label.toLowerCase()}`);
  return parts.length === 0 ? 'Not refined yet' : parts.join(' · ');
}

/** The newest lifecycle row per task id; rows arrive newest first. */
function newestByTask(
  implementations: LifecycleImplementation[],
): Map<string, ImplementationView> {
  const byTask = new Map<string, ImplementationView>();
  for (const implementation of implementations) {
    const key = taskKey(implementation.taskId);
    if (key === null || byTask.has(key)) {
      continue;
    }
    byTask.set(key, presentImplementation(implementation));
  }
  return byTask;
}

/** A backlog id normalized for joining; null for a missing id. */
function taskKey(id: string | null): string | null {
  if (id === null) {
    return null;
  }
  const trimmed = id.trim();
  return trimmed === '' ? null : trimmed.toUpperCase();
}

function isKey(value: string | null): value is string {
  return value !== null;
}
