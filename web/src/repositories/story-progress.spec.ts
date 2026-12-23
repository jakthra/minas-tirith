import type { LifecycleImplementation } from '../lifecycle/lifecycle-state.service.js';
import type {
  BacklogStory,
  BacklogTask,
  BacklogTaskSource,
  MergeOutcome,
  ProviderRelease,
} from './provider-backlog.service.js';
import { buildStoryProgress } from './story-progress.js';

const NOW = new Date('2026-12-20T12:00:00Z');

const BRANCH_SOURCE: BacklogTaskSource = {
  kind: 'branch',
  label: 'main',
  url: null,
};

function story(id: string | null, title = `Story ${id}`): BacklogStory {
  return { id, title, url: id === null ? null : `http://forgejo.test/src/branch/main/${id}.md` };
}

function task(id: string, parentId: string | null, title = `Task ${id}`): BacklogTask {
  return {
    id,
    title,
    url: `http://forgejo.test/src/branch/main/${id}.md`,
    parentId,
    source: BRANCH_SOURCE,
  };
}

function implementation(
  taskId: string,
  status: string,
  mrNumber: number | null = null,
  overrides: Partial<LifecycleImplementation> = {},
): LifecycleImplementation {
  return {
    taskId,
    implementBranch: `implement/${taskId.toLowerCase()}-abc1234`,
    status,
    mrNumber,
    mrUrl: mrNumber === null ? null : `http://forgejo.test/pulls/${mrNumber}`,
    handOffRound: 1,
    updatedAt: new Date('2026-12-19T12:00:00Z'),
    failureReason: null,
    ...overrides,
  };
}

function mergedOutcome(mrNumber: number, mergedAt = new Date('2026-12-01T10:00:00Z')): MergeOutcome {
  return {
    mrNumber,
    merged: true,
    mergedAt,
    mergeCommitSha: `sha-${mrNumber}`,
    baseRef: 'main',
    url: `http://forgejo.test/pulls/${mrNumber}`,
    release: null,
  };
}

function release(tagName = 'v1.0.0', publishedAt = new Date('2026-12-05T10:00:00Z')): ProviderRelease {
  return {
    tagName,
    url: `http://forgejo.test/releases/tag/${tagName}`,
    targetCommitish: 'main',
    publishedAt,
  };
}

function view(input: {
  stories?: BacklogStory[];
  tasks?: BacklogTask[];
  implementations?: LifecycleImplementation[];
  outcomes?: MergeOutcome[];
}) {
  return buildStoryProgress({
    stories: input.stories ?? [story('TASK-1')],
    tasks: input.tasks ?? [],
    implementations: input.implementations ?? [],
    outcomes: input.outcomes ?? [],
    now: NOW,
  });
}

describe('story progress', () => {
  it('groups the tasks refined from each story under it', () => {
    const progress = view({
      stories: [story('TASK-1', 'Add a splash screen'), story('TASK-2', 'Add settings')],
      tasks: [
        task('TASK-10', 'TASK-1', 'Draw the splash'),
        task('TASK-11', 'TASK-2', 'Store a setting'),
        task('TASK-12', 'TASK-1', 'Animate the splash'),
      ],
    });

    expect(progress.stories.map((entry) => entry.id)).toEqual(['TASK-1', 'TASK-2']);
    expect(progress.stories[0]?.tasks.map((entry) => entry.id)).toEqual(['TASK-10', 'TASK-12']);
    expect(progress.stories[1]?.tasks.map((entry) => entry.id)).toEqual(['TASK-11']);
    expect(progress.unlinked).toEqual([]);
    expect(progress.lifecycleOnly).toEqual([]);
  });

  it('places a task in each of the five states, in pipeline order', () => {
    const progress = view({
      tasks: [
        task('TASK-2', 'TASK-1'),
        task('TASK-3', 'TASK-1'),
        task('TASK-4', 'TASK-1'),
        task('TASK-5', 'TASK-1'),
        task('TASK-6', 'TASK-1'),
      ],
      implementations: [
        implementation('TASK-3', 'implementation_started', 13),
        implementation('TASK-4', 'ready_for_review', 14),
        implementation('TASK-5', 'awaiting_refiner', 15),
        implementation('TASK-6', 'ready_for_review', 16),
      ],
      outcomes: [
        mergedOutcome(15),
        { ...mergedOutcome(16, new Date('2026-12-03T10:00:00Z')), release: release() },
      ],
    });

    const storyView = progress.stories[0]!;
    expect(storyView.tasks.map((entry) => entry.state)).toEqual([
      'not-started',
      'implementing',
      'implemented',
      'merged',
      'released',
    ]);
    expect(storyView.tasks.map((entry) => entry.stateLabel)).toEqual([
      'Not started',
      'Implementing',
      'Implemented',
      'Merged',
      'Released',
    ]);
    expect(storyView.summary).toBe(
      '1 not started · 1 implementing · 1 implemented · 1 merged · 1 released',
    );
    expect(storyView.progress).toEqual([
      { state: 'not-started', label: 'Not started', count: 1 },
      { state: 'implementing', label: 'Implementing', count: 1 },
      { state: 'implemented', label: 'Implemented', count: 1 },
      { state: 'merged', label: 'Merged', count: 1 },
      { state: 'released', label: 'Released', count: 1 },
    ]);
    expect(progress.totals.find((count) => count.state === 'released')?.count).toBe(1);
    expect(progress.totalTasks).toBe(5);
  });

  it('prefers merged over implemented and released over merged', () => {
    const progress = view({
      tasks: [task('TASK-2', 'TASK-1'), task('TASK-3', 'TASK-1')],
      implementations: [
        implementation('TASK-2', 'ready_for_review', 21),
        implementation('TASK-3', 'ready_for_review', 22),
      ],
      outcomes: [
        mergedOutcome(21),
        { ...mergedOutcome(22), release: release('v2.0.0') },
      ],
    });

    const tasks = progress.stories[0]!.tasks;
    expect(tasks[0]?.state).toBe('merged');
    expect(tasks[1]?.state).toBe('released');
    // A merged task does not carry lifecycle detail; its merge does.
    expect(tasks[0]?.lifecycle).toBeNull();
    expect(tasks[0]?.mergedLabel).toBe('19 days ago');
    expect(tasks[1]?.release?.tagName).toBe('v2.0.0');
    expect(tasks[1]?.releasedLabel).toBe('15 days ago');
  });

  it('keeps a failed attempt as implementing and carries its failure detail', () => {
    const progress = view({
      tasks: [task('TASK-2', 'TASK-1')],
      implementations: [
        implementation('TASK-2', 'terminal_failure', 31, { failureReason: 'provider rejected the branch' }),
      ],
    });

    const taskView = progress.stories[0]!.tasks[0]!;
    expect(taskView.state).toBe('implementing');
    expect(taskView.lifecycle?.statusLabel).toBe('Terminal failure');
    expect(taskView.lifecycle?.failureReason).toBe('provider rejected the branch');
  });

  it('flags a pending human decision on an awaiting_user task', () => {
    const progress = view({
      tasks: [task('TASK-2', 'TASK-1')],
      implementations: [implementation('TASK-2', 'awaiting_user', 32)],
    });

    const taskView = progress.stories[0]!.tasks[0]!;
    expect(taskView.state).toBe('implementing');
    expect(taskView.lifecycle?.tone).toBe('attention');
    expect(taskView.lifecycle?.progress.handOff).toEqual({ round: 1, bound: 3 });
    expect(taskView.lifecycle?.progress.detail).toContain('A human decision is pending');
  });

  it('flags a lifecycle status it does not know without dropping the work', () => {
    const progress = view({
      tasks: [task('TASK-2', 'TASK-1')],
      implementations: [implementation('TASK-2', 'brand_new_state', 33)],
    });

    const taskView = progress.stories[0]!.tasks[0]!;
    expect(taskView.state).toBe('implementing');
    expect(taskView.unknownStatus).toBe(true);
    expect(taskView.lifecycle?.progress.known).toBe(false);
  });

  it('shows an explicit not-refined state for a story without tasks', () => {
    const progress = view({ stories: [story('TASK-1')], tasks: [] });

    expect(progress.stories[0]).toMatchObject({
      notRefined: true,
      summary: 'Not refined yet',
      progress: [],
      tasks: [],
    });
  });

  it('keeps tasks without a story in an unlinked group', () => {
    const progress = view({
      stories: [story('TASK-1')],
      tasks: [
        task('TASK-2', 'TASK-1'),
        task('TASK-3', 'TASK-9', 'An orphan task'),
        task('TASK-4', null, 'A legacy task'),
      ],
    });

    expect(progress.stories[0]?.tasks.map((entry) => entry.id)).toEqual(['TASK-2']);
    expect(progress.unlinked.map((entry) => entry.id)).toEqual(['TASK-3', 'TASK-4']);
    expect(progress.lifecycleOnly).toEqual([]);
  });

  it('keeps lifecycle rows without a task file in a lifecycle-only group', () => {
    const progress = view({
      stories: [story('TASK-1')],
      tasks: [task('TASK-2', 'TASK-1')],
      implementations: [
        implementation('TASK-2', 'implementation_started', 41),
        implementation('TASK-77', 'ready_for_review', 42),
      ],
    });

    expect(progress.lifecycleOnly.map((entry) => entry.id)).toEqual(['TASK-77']);
    expect(progress.lifecycleOnly[0]).toMatchObject({
      title: 'TASK-77',
      state: 'implemented',
      source: null,
      parentId: null,
    });
    // The orphaned row still counts in the page totals.
    expect(progress.totalTasks).toBe(2);
    expect(progress.totals.find((count) => count.state === 'implemented')?.count).toBe(1);
  });

  it('joins lifecycle rows to tasks without case sensitivity and keeps the newest row', () => {
    const progress = view({
      tasks: [task('TASK-2', 'TASK-1')],
      implementations: [
        implementation('task-2', 'ready_for_review', 51),
        implementation('TASK-2', 'implementation_started', 50),
      ],
    });

    const taskView = progress.stories[0]!.tasks[0]!;
    expect(taskView.state).toBe('implemented');
    expect(taskView.mrNumber).toBe(51);
    expect(progress.lifecycleOnly).toEqual([]);
  });

  it('marks refined tasks from an open merge request with their source', () => {
    const proposal: BacklogTask = {
      ...task('TASK-3', 'TASK-1', 'Draw the splash'),
      source: {
        kind: 'merge-request',
        label: '!8 · refine/task-1-abc',
        url: 'http://forgejo.test/pulls/8',
      },
    };
    const progress = view({ tasks: [proposal] });

    expect(progress.stories[0]?.tasks[0]).toMatchObject({
      state: 'not-started',
      source: { kind: 'merge-request', label: '!8 · refine/task-1-abc' },
    });
  });
});
