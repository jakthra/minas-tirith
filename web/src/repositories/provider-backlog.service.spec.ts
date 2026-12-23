import { createServer, type Server } from 'node:http';
import type { AddressInfo } from 'node:net';
import { mkdtemp, rm, writeFile } from 'node:fs/promises';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { WatchedConfigService } from '../watched/watched-config.service.js';
import { coordinatesOf, ProviderBacklogService } from './provider-backlog.service.js';

/** One scripted route: a status and a JSON body. */
interface Route {
  status: number;
  body?: unknown;
}

/** One repository as the stub serves it. */
interface StubRepo {
  /** The repository details answer; a non-200 fails the read. */
  detailsStatus?: number;
  defaultBranch?: string;
  /** The backlog/tasks listing per ref; a ref left out answers 404. */
  listings: Record<string, { type: string; path: string; html_url: string }[]>;
  /** File content per `ref|path`; a file left out answers 404. */
  files: Record<string, string>;
  /** The open pull requests the listing endpoint answers. */
  pulls?: unknown[];
  /** The releases the release endpoint answers. */
  releases?: unknown[];
  /** A release read status other than 200. */
  releasesStatus?: number;
  /** Pull detail answers by number; a number left out answers 404. */
  pullDetails?: Record<number, unknown>;
  /** A pull detail read status other than 200, by number. */
  pullDetailStatus?: Record<number, number>;
}

/**
 * A scripted Forgejo serving one repository at `acme/widgets`. Requests
 * are recorded so tests can assert the Authorization header the service
 * sends — the only place the access token may appear.
 */
class StubForgejo {
  private readonly server: Server;
  private repo: StubRepo | null = null;
  base = '';
  readonly requests: { path: string; authorization: string | null }[] = [];

  constructor() {
    this.server = createServer((request, response) => {
      const [pathname, search = ''] = (request.url ?? '').split('?');
      this.requests.push({
        path: pathname,
        authorization: request.headers.authorization ?? null,
      });
      const route = this.route(pathname, new URLSearchParams(search));
      response.statusCode = route?.status ?? 404;
      response.setHeader('content-type', 'application/json');
      response.end(JSON.stringify(route?.body ?? {}));
    });
  }

  /** Starts the stub and returns its base URL, e.g. http://127.0.0.1:PORT. */
  async start(): Promise<string> {
    await new Promise<void>((resolve) => this.server.listen(0, '127.0.0.1', resolve));
    const address = this.server.address() as AddressInfo;
    this.base = `http://127.0.0.1:${address.port}`;
    return this.base;
  }

  async close(): Promise<void> {
    await new Promise<void>((resolve) => this.server.close(() => resolve()));
  }

  /** Serves one repository's answers. */
  serve(repo: StubRepo): void {
    this.repo = repo;
  }

  private route(path: string, query: URLSearchParams): Route | undefined {
    const repo = this.repo;
    if (!repo) {
      return undefined;
    }
    const ref = query.get('ref') ?? '';
    if (path === '/api/v1/repos/acme/widgets') {
      if (repo.detailsStatus !== undefined && repo.detailsStatus !== 200) {
        return { status: repo.detailsStatus, body: { message: 'boom' } };
      }
      return { status: 200, body: { default_branch: repo.defaultBranch ?? 'main' } };
    }
    if (path === '/api/v1/repos/acme/widgets/pulls') {
      return { status: 200, body: repo.pulls ?? [] };
    }
    if (path === '/api/v1/repos/acme/widgets/releases') {
      return { status: repo.releasesStatus ?? 200, body: repo.releases ?? [] };
    }
    const pull = path.match(/^\/api\/v1\/repos\/acme\/widgets\/pulls\/(\d+)$/);
    if (pull) {
      const number = Number(pull[1]);
      const status = repo.pullDetailStatus?.[number];
      if (status !== undefined && status !== 200) {
        return { status, body: { message: 'boom' } };
      }
      const detail = repo.pullDetails?.[number];
      return detail === undefined ? { status: 404 } : { status: 200, body: detail };
    }
    if (path === '/api/v1/repos/acme/widgets/contents/backlog/tasks') {
      const listing = repo.listings[ref];
      return listing ? { status: 200, body: listing } : { status: 404 };
    }
    const file = path.match(/^\/api\/v1\/repos\/acme\/widgets\/contents\/(.+)$/);
    if (file) {
      const content = repo.files[`${ref}|${decodeURIComponent(file[1] ?? '')}`];
      return content === undefined
        ? { status: 404 }
        : { status: 200, body: { content: Buffer.from(content).toString('base64'), encoding: 'base64' } };
    }
    return undefined;
  }
}

/** A markdown file's listing entry, as the contents API sends it. */
function fileEntry(base: string, ref: string, path: string): {
  type: string;
  path: string;
  html_url: string;
} {
  return {
    type: 'file',
    path,
    html_url: itemUrl(base, ref, path),
  };
}

/** The file page URL the provider serves, with the path encoded. */
function itemUrl(base: string, ref: string, path: string): string {
  const encoded = path
    .split('/')
    .map((segment) => encodeURIComponent(segment))
    .join('/');
  return `${base}/acme/widgets/src/branch/${encodeURIComponent(ref)}/${encoded}`;
}

const STORY_PATH = 'backlog/tasks/task-1 - Add-a-splash-screen.md';
const TASK_PATH = 'backlog/tasks/task-002 - Add-the-Bubble-Tea-dependency.md';
const PROPOSED_PATH = 'backlog/tasks/task-003 - Draw-the-splash-screen.md';
const REFINEMENT_BRANCH = 'refine/task-1-add-a-splash-screen-b30c2d3567a2';

const STORY_CONTENT = `---
id: TASK-1
title: Add a splash screen
type: feature
---

As a user, I want a splash screen when the app starts.
`;

const TASK_CONTENT = `---
id: TASK-002
title: Add the Bubble Tea dependency
parent_task_id: TASK-1
type: task
---

Add the Bubble Tea dependency to go.mod.
`;

const PROPOSED_CONTENT = `---
id: TASK-003
title: Draw the splash screen
parent_task_id: TASK-1
type: task
---

Draw the splash screen in the view.
`;

describe('ProviderBacklogService', () => {
  let directory: string;
  let fileNumber: number;

  beforeAll(async () => {
    directory = await mkdtemp(join(tmpdir(), 'minas-tirith-provider-backlog-'));
  });

  afterAll(async () => {
    await rm(directory, { recursive: true, force: true });
  });

  beforeEach(() => {
    fileNumber = 0;
  });

  /** Writes one watched config; the repository URL names the stub. */
  async function config(content: string): Promise<string> {
    const path = join(directory, `watched-${fileNumber++}.yaml`);
    await writeFile(path, content);
    return path;
  }

  function service(configPath: string): ProviderBacklogService {
    return new ProviderBacklogService(new WatchedConfigService(configPath));
  }

  async function watchedConfig(base: string, token: string): Promise<string> {
    return config(`repos:
  - project: Widgets
    secret: s3cret
    ${token ? `token: ${token}` : ''}
    url: ${base}/acme/widgets
`);
  }

  it('lists the stories and parent-linked tasks of the default branch', async () => {
    const stub = new StubForgejo();
    const base = await stub.start();
    stub.serve({
      listings: {
        main: [
          fileEntry(base, 'main', STORY_PATH),
          fileEntry(base, 'main', TASK_PATH),
          { type: 'dir', path: 'backlog/tasks/notes', html_url: `${base}/acme/widgets` },
        ],
      },
      files: {
        [`main|${STORY_PATH}`]: STORY_CONTENT,
        [`main|${TASK_PATH}`]: TASK_CONTENT,
      },
    });
    const configPath = await watchedConfig(base, 'widget-token');

    try {
      const result = await service(configPath).overview('Widgets');

      expect(result).toEqual({
        status: 'ok',
        overview: {
          branch: 'main',
          stories: [
            {
              id: 'TASK-1',
              title: 'Add a splash screen',
              url: itemUrl(base, 'main', STORY_PATH),
            },
          ],
          tasks: [
            {
              id: 'TASK-002',
              title: 'Add the Bubble Tea dependency',
              url: itemUrl(base, 'main', TASK_PATH),
              parentId: 'TASK-1',
              source: { kind: 'branch', label: 'main', url: null },
            },
          ],
        },
      });
      // The token authenticates the reads and appears nowhere else.
      expect(stub.requests.length).toBeGreaterThan(0);
      for (const request of stub.requests) {
        expect(request.authorization).toBe('token widget-token');
      }
    } finally {
      await stub.close();
    }
  });

  it('adds the tasks of an open refinement merge request', async () => {
    const stub = new StubForgejo();
    const base = await stub.start();
    stub.serve({
      listings: {
        main: [fileEntry(base, 'main', STORY_PATH), fileEntry(base, 'main', TASK_PATH)],
        [REFINEMENT_BRANCH]: [
          fileEntry(base, REFINEMENT_BRANCH, STORY_PATH),
          fileEntry(base, REFINEMENT_BRANCH, PROPOSED_PATH),
        ],
      },
      files: {
        [`main|${STORY_PATH}`]: STORY_CONTENT,
        [`main|${TASK_PATH}`]: TASK_CONTENT,
        [`${REFINEMENT_BRANCH}|${STORY_PATH}`]: STORY_CONTENT,
        [`${REFINEMENT_BRANCH}|${PROPOSED_PATH}`]: PROPOSED_CONTENT,
      },
      pulls: [
        {
          number: 8,
          title: 'Refine TASK-1: Add a splash screen',
          html_url: `${base}/acme/widgets/pulls/8`,
          head: { ref: REFINEMENT_BRANCH },
          base: { ref: 'main' },
        },
        {
          number: 12,
          title: 'Implement TASK-002: Add the Bubble Tea dependency',
          html_url: `${base}/acme/widgets/pulls/12`,
          head: { ref: 'implement/task-002-add-the-bubble-tea-dependency-abc123' },
          base: { ref: 'main' },
        },
      ],
    });
    const configPath = await watchedConfig(base, '');

    try {
      const result = await service(configPath).overview('Widgets');

      expect(result).toEqual({
        status: 'ok',
        overview: {
          branch: 'main',
          stories: [
            {
              id: 'TASK-1',
              title: 'Add a splash screen',
              url: itemUrl(base, 'main', STORY_PATH),
            },
          ],
          tasks: [
            {
              id: 'TASK-002',
              title: 'Add the Bubble Tea dependency',
              url: itemUrl(base, 'main', TASK_PATH),
              parentId: 'TASK-1',
              source: { kind: 'branch', label: 'main', url: null },
            },
            {
              id: 'TASK-003',
              title: 'Draw the splash screen',
              url: itemUrl(base, REFINEMENT_BRANCH, PROPOSED_PATH),
              parentId: 'TASK-1',
              source: {
                kind: 'merge-request',
                label: `!8 · ${REFINEMENT_BRANCH}`,
                url: `${base}/acme/widgets/pulls/8`,
              },
            },
          ],
        },
      });
      // A repository whose entry carries no token reads without one.
      for (const request of stub.requests) {
        expect(request.authorization).toBeNull();
      }
    } finally {
      await stub.close();
    }
  });

  it('classifies by frontmatter type, falls back to the file name, and leaves the parent empty', async () => {
    const plainPath = 'backlog/tasks/task-4 - A-plain-story.md';
    const capitalizedPath = 'backlog/tasks/task-5 - Capitalized-type.md';
    const stub = new StubForgejo();
    const base = await stub.start();
    stub.serve({
      listings: {
        main: [fileEntry(base, 'main', plainPath), fileEntry(base, 'main', capitalizedPath)],
      },
      files: {
        [`main|${plainPath}`]: 'No frontmatter at all, just a story body.\n',
        [`main|${capitalizedPath}`]:
          '---\nid: TASK-5\ntitle: Capitalized type\ntype: Task\n---\n\nBody.\n',
      },
    });
    const configPath = await watchedConfig(base, '');

    try {
      const result = await service(configPath).overview('Widgets');

      expect(result).toEqual({
        status: 'ok',
        overview: {
          branch: 'main',
          stories: [
            {
              id: null,
              title: 'task-4 - A-plain-story',
              url: itemUrl(base, 'main', plainPath),
            },
          ],
          tasks: [
            {
              id: 'TASK-5',
              title: 'Capitalized type',
              url: itemUrl(base, 'main', capitalizedPath),
              parentId: null,
              source: { kind: 'branch', label: 'main', url: null },
            },
          ],
        },
      });
    } finally {
      await stub.close();
    }
  });

  it('reports a repository without a backlog directory as empty, not failed', async () => {
    const stub = new StubForgejo();
    const base = await stub.start();
    stub.serve({ listings: {}, files: {} });
    const configPath = await watchedConfig(base, '');

    try {
      expect(await service(configPath).overview('Widgets')).toEqual({
        status: 'ok',
        overview: { branch: 'main', stories: [], tasks: [] },
      });
    } finally {
      await stub.close();
    }
  });

  it('answers not-configured for an entry without a repository URL', async () => {
    const configPath = await config(`repos:
  - project: Widgets
    secret: s3cret
`);

    const overview = await service(configPath).overview('Widgets');
    expect(overview.status).toBe('not-configured');
    expect(overview.status === 'not-configured' && overview.message).toContain('repository URL');
    expect((await service(configPath).outcomes('Widgets', [3])).status).toBe('not-configured');
  });

  it('maps a provider overview failure to a readable unavailable state without the token', async () => {
    const stub = new StubForgejo();
    const base = await stub.start();
    stub.serve({
      detailsStatus: 500,
      listings: {},
      files: {},
    });
    const configPath = await watchedConfig(base, 'widget-token');

    try {
      const overview = await service(configPath).overview('Widgets');

      expect(overview).toEqual({
        status: 'unavailable',
        message: expect.stringContaining('could not be read from the provider') as string,
      });
      if (overview.status === 'unavailable') {
        expect(overview.message).not.toContain('widget-token');
        expect(overview.message).not.toContain('boom');
      }
    } finally {
      await stub.close();
    }
  });

  it('maps merged and released states from the provider merge request and releases', async () => {
    const stub = new StubForgejo();
    const base = await stub.start();
    stub.serve({
      listings: {},
      files: {},
      releases: [
        {
          tag_name: 'v0.1.0',
          html_url: `${base}/acme/widgets/releases/tag/v0.1.0`,
          target_commitish: 'main',
          published_at: '2026-12-01T10:00:00Z',
          draft: false,
        },
        {
          // An empty target means the default branch.
          tag_name: 'v0.2.0',
          html_url: `${base}/acme/widgets/releases/tag/v0.2.0`,
          target_commitish: '',
          published_at: '2026-12-10T10:00:00Z',
          draft: false,
        },
        {
          // Drafts ship nothing and are ignored.
          tag_name: 'v0.3.0',
          html_url: `${base}/acme/widgets/releases/tag/v0.3.0`,
          target_commitish: 'main',
          published_at: '2026-12-20T10:00:00Z',
          draft: true,
        },
      ],
      pullDetails: {
        21: mergedPull(base, 21, '2026-11-20T10:00:00Z', 'main'),
        22: mergedPull(base, 22, '2026-12-15T10:00:00Z', 'main'),
        23: mergedPull(base, 23, '2026-11-01T10:00:00Z', 'develop'),
        24: { ...mergedPull(base, 24, null, 'main'), merged: false, merged_at: null },
      },
      pullDetailStatus: { 25: 500 },
    });
    const configPath = await watchedConfig(base, '');

    try {
      const result = await service(configPath).outcomes('Widgets', [21, 22, 23, 24, 26]);
      // The 404 request (26) is a stale row, not merged.
      expect(result.status).toBe('ok');
      if (result.status !== 'ok') {
        return;
      }
      const byNumber = new Map(result.outcomes.map((outcome) => [outcome.mrNumber, outcome]));
      // Covered by the first release published after the merge.
      expect(byNumber.get(21)).toMatchObject({
        merged: true,
        mrNumber: 21,
        baseRef: 'main',
        release: { tagName: 'v0.1.0' },
      });
      // Merged after v0.1.0; v0.3.0 is a draft, so nothing covers it.
      expect(byNumber.get(22)).toMatchObject({ merged: true, release: null });
      // Released from another branch, so main's releases do not cover it.
      expect(byNumber.get(23)).toMatchObject({ merged: true, release: null });
      // The provider never merged it.
      expect(byNumber.get(24)).toMatchObject({ merged: false, mergedAt: null, release: null });
      // A merge request the provider no longer has is not merged.
      expect(byNumber.get(26)).toMatchObject({
        mrNumber: 26,
        merged: false,
        mergedAt: null,
        url: null,
        release: null,
      });

      // Every requested merge request is read once, plus the releases.
      const reads = stub.requests.filter((request) => request.path.includes('/pulls/'));
      expect(reads).toHaveLength(5);
    } finally {
      await stub.close();
    }
  });

  it('covers a merge with a release whose empty target is the default branch', async () => {
    const stub = new StubForgejo();
    const base = await stub.start();
    stub.serve({
      listings: {},
      files: {},
      defaultBranch: 'develop',
      releases: [
        {
          tag_name: 'v1.0.0',
          html_url: `${base}/acme/widgets/releases/tag/v1.0.0`,
          target_commitish: '',
          published_at: '2026-12-01T10:00:00Z',
          draft: false,
        },
      ],
      pullDetails: { 31: mergedPull(base, 31, '2026-11-30T10:00:00Z', 'develop') },
    });
    const configPath = await watchedConfig(base, '');

    try {
      const result = await service(configPath).outcomes('Widgets', [31]);

      expect(result).toMatchObject({
        status: 'ok',
        outcomes: [{ mrNumber: 31, merged: true, release: { tagName: 'v1.0.0' } }],
      });
    } finally {
      await stub.close();
    }
  });

  it('reads no merge requests when none are asked for', async () => {
    const stub = new StubForgejo();
    const base = await stub.start();
    stub.serve({ listings: {}, files: {} });
    const configPath = await watchedConfig(base, '');

    try {
      expect(await service(configPath).outcomes('Widgets', [])).toEqual({
        status: 'ok',
        outcomes: [],
      });
      expect(stub.requests).toHaveLength(0);
    } finally {
      await stub.close();
    }
  });

  it('maps an unreadable release or merge request to unavailable without the token', async () => {
    const releasesFail = new StubForgejo();
    const releasesBase = await releasesFail.start();
    releasesFail.serve({ listings: {}, files: {}, releasesStatus: 500 });
    const releasesConfig = await watchedConfig(releasesBase, 'widget-token');

    try {
      const result = await service(releasesConfig).outcomes('Widgets', [3]);
      expect(result.status).toBe('unavailable');
      if (result.status === 'unavailable') {
        expect(result.message).not.toContain('widget-token');
        expect(result.message).not.toContain('boom');
      }
    } finally {
      await releasesFail.close();
    }

    const pullFails = new StubForgejo();
    const pullBase = await pullFails.start();
    pullFails.serve({ listings: {}, files: {}, pullDetailStatus: { 4: 500 } });
    const pullConfig = await watchedConfig(pullBase, 'widget-token');

    try {
      expect((await service(pullConfig).outcomes('Widgets', [4])).status).toBe('unavailable');
    } finally {
      await pullFails.close();
    }
  });

  it('maps a broken watched config and an unwatched project to unavailable', async () => {
    const overview = await service(join(directory, 'missing.yaml')).overview('Widgets');
    expect(overview.status).toBe('unavailable');

    const configPath = await config(`repos:
  - project: Widgets
    secret: s3cret
    url: http://127.0.0.1:1/acme/widgets
`);
    expect((await service(configPath).overview('Another')).status).toBe('unavailable');
  });

  it('resolves the provider coordinates from a repository URL', () => {
    expect(coordinatesOf('https://forgejo.example.com/acme/widgets')).toEqual({
      apiBase: 'https://forgejo.example.com/api/v1',
      repo: 'acme/widgets',
    });
    // An instance serving under a subpath keeps the subpath in the base.
    expect(coordinatesOf('http://localhost:3000/forgejo/root/BeanieGenie')).toEqual({
      apiBase: 'http://localhost:3000/forgejo/api/v1',
      repo: 'root/BeanieGenie',
    });
    expect(coordinatesOf('http://localhost:3000/root/BeanieGenie.git')).toEqual({
      apiBase: 'http://localhost:3000/api/v1',
      repo: 'root/BeanieGenie',
    });
    expect(coordinatesOf(undefined)).toBeNull();
    expect(coordinatesOf('http://localhost:3000/BeanieGenie')).toBeNull();
    expect(coordinatesOf('ftp://localhost:3000/root/BeanieGenie')).toBeNull();
  });
});

/** One merged merge request as the pull detail endpoint sends it. */
function mergedPull(base: string, number: number, mergedAt: string | null, baseRef: string): Record<string, unknown> {
  return {
    number,
    merged: mergedAt !== null,
    merged_at: mergedAt,
    merge_commit_sha: mergedAt === null ? null : `sha-${number}`,
    html_url: `${base}/acme/widgets/pulls/${number}`,
    base: { ref: baseRef },
  };
}
