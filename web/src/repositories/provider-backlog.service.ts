import { Injectable, Logger } from '@nestjs/common';
import { load as loadYaml } from 'js-yaml';
import { WatchedConfigService } from '../watched/watched-config.service.js';

/**
 * Reads one watched repository's backlog and its downstream outcome —
 * the stories committed to the default branch, the refined tasks (with
 * their story link), the merge-request state of each implementation, and
 * the repository's releases — for the story-progress page.
 *
 * The repository's coordinates come from its watched-config entry: the
 * repository URL names the provider instance (its origin, including any
 * subpath) and the repository (its last two path segments), and the
 * optional access token authenticates reads that need one. An entry
 * without a usable repository URL is a not-configured state, not an
 * error: the operator can add the URL the installer already records for
 * repositories added from the page.
 *
 * Which file is a task and which a story is decided exactly as the Go
 * side decides it (`src/internal/worker/backlog`, the single decision
 * point the agents are routed by): the frontmatter `type` — `task` is a
 * task, anything else a story. The refinement agent's open merge
 * requests are recognized the same way, by their `refine/*` head branch.
 *
 * The access token travels only in the Authorization header. Results
 * carry display-safe fields only, and a provider or read failure becomes
 * an unavailable page state with a generic message; the details go to the
 * log, which the provider's error body never reaches, so no token or
 * secret can leak onto a page.
 */

/** The repository directory holding backlog items (mirror of backlog.Dir). */
const BACKLOG_DIR = 'backlog/tasks';

/** Refinement branches the review agent commits to (mirror of backlog.RefinementBranchPrefix). */
const REFINEMENT_BRANCH_PREFIX = 'refine/';

/** How long one provider request may take before the read fails. */
const REQUEST_TIMEOUT_MS = 10_000;

/** Open merge requests asked for per read; a repository has far fewer. */
const OPEN_PULLS_LIMIT = 50;

/** Releases asked for per read; the provider's maximum page size. */
const RELEASES_LIMIT = 50;

const NOT_CONFIGURED_MESSAGE =
  "This repository's watched-config entry has no usable repository URL, " +
  'so its backlog cannot be read from the provider. Add the repository URL ' +
  'to the entry — repositories added from this page record it automatically.';

const UNAVAILABLE_MESSAGE =
  'The repository backlog could not be read from the provider. ' +
  'Check that the provider is reachable and that the repository URL in the ' +
  'watched config is correct.';

/** One story (requirement) on the repository's default branch. */
export interface BacklogStory {
  /** The story's backlog id from its frontmatter, e.g. TASK-1. */
  id: string | null;
  /** The story's title from its frontmatter, or its file name. */
  title: string;
  /** The story file's page on the provider, when the provider gives one. */
  url: string | null;
}

/** Where a listed task comes from: the default branch, or an open refinement merge request. */
export interface BacklogTaskSource {
  kind: 'branch' | 'merge-request';
  /** The branch name, or the merge request with its branch. */
  label: string;
  /** The merge request's page, for merge-request sources. */
  url: string | null;
}

/** One refined task, from the default branch or an open refinement merge request. */
export interface BacklogTask extends BacklogStory {
  /** The story's backlog id from the task's `parent_task_id`, or null. */
  parentId: string | null;
  source: BacklogTaskSource;
}

/** One default-branch read: the branch, its stories, and its refined tasks. */
export interface BacklogOverview {
  /** The repository's default branch, e.g. main. */
  branch: string;
  stories: BacklogStory[];
  tasks: BacklogTask[];
}

export type OverviewResult =
  | { status: 'ok'; overview: BacklogOverview }
  | { status: 'not-configured'; message: string }
  | { status: 'unavailable'; message: string };

/** One provider release considered for coverage. */
export interface ProviderRelease {
  /** The release tag, e.g. v1.2.0. */
  tagName: string;
  /** The release's page, when the provider gives one. */
  url: string | null;
  /** The branch the release targets; empty means the default branch. */
  targetCommitish: string;
  publishedAt: Date;
}

/** One implementation merge request's provider state, with any release covering it. */
export interface MergeOutcome {
  mrNumber: number;
  /** True only when the provider reports the merge request merged. */
  merged: boolean;
  mergedAt: Date | null;
  mergeCommitSha: string | null;
  /** The merge request's base branch, when the provider names one. */
  baseRef: string | null;
  url: string | null;
  /** The published release that shipped this merge, or null. */
  release: ProviderRelease | null;
}

export type OutcomesResult =
  | { status: 'ok'; outcomes: MergeOutcome[] }
  | { status: 'not-configured'; message: string }
  | { status: 'unavailable'; message: string };

/** One provider API answer: a body, a not-found, or a failure. */
type ApiResponse =
  | { status: 'ok'; body: unknown }
  | { status: 'not-found' }
  | { status: 'error' };

/** The provider coordinates resolved from a watched entry's repository URL. */
interface Coordinates {
  /** The provider's API root, e.g. http://localhost:3000/api/v1. */
  apiBase: string;
  /** The repository's full name, e.g. root/Odin. */
  repo: string;
  /** The repository's access token, when its entry provides one. */
  token?: string;
}

/** How the watched config resolved for one read. */
type ResolvedConfig =
  | { status: 'configured'; coordinates: Coordinates }
  | { status: 'not-configured' }
  | { status: 'unreadable' };

/** One backlog file parsed: its kind, identity, story link, and URL. */
interface ParsedItem {
  kind: 'story' | 'task';
  id: string | null;
  title: string;
  parentId: string | null;
  url: string | null;
}

/** A read the provider did not answer; the page state is unavailable. */
class ProviderReadError extends Error {}

@Injectable()
export class ProviderBacklogService {
  private readonly logger = new Logger(ProviderBacklogService.name);

  constructor(private readonly watchedConfig: WatchedConfigService) {}

  /**
   * The repository's default branch with the stories (requirements) and
   * refined tasks committed to it, plus the tasks an open refinement
   * merge request (`refine/*` head branch) proposes. A repository
   * without a backlog directory has no items — an ok result.
   */
  async overview(project: string): Promise<OverviewResult> {
    const resolved = await this.resolve(project);
    if (resolved.status === 'not-configured') {
      return { status: 'not-configured', message: NOT_CONFIGURED_MESSAGE };
    }
    if (resolved.status === 'unreadable') {
      return { status: 'unavailable', message: UNAVAILABLE_MESSAGE };
    }

    const coordinates = resolved.coordinates;
    try {
      const branch = await this.defaultBranch(coordinates);
      const items = await this.itemsOn(coordinates, branch);
      const stories: BacklogStory[] = items
        .filter((item) => item.kind === 'story')
        .map(({ id, title, url }) => ({ id, title, url }));
      const tasks: BacklogTask[] = items
        .filter((item) => item.kind === 'task')
        .map((item) => ({
          id: item.id,
          title: item.title,
          url: item.url,
          parentId: item.parentId,
          source: { kind: 'branch', label: branch, url: null },
        }));

      for (const pull of await this.openPulls(coordinates)) {
        const head = pullHeadRef(pull);
        if (head === null || !head.startsWith(REFINEMENT_BRANCH_PREFIX)) {
          continue;
        }
        const source: BacklogTaskSource = {
          kind: 'merge-request',
          label: `!${pullNumber(pull)} · ${head}`,
          url: safeHttpUrl(pullHtmlUrl(pull)),
        };
        const proposed = await this.itemsOn(coordinates, head);
        tasks.push(
          ...proposed
            .filter((item) => item.kind === 'task')
            .map((item) => ({
              id: item.id,
              title: item.title,
              url: item.url,
              parentId: item.parentId,
              source,
            })),
        );
      }

      return { status: 'ok', overview: { branch, stories, tasks } };
    } catch (error) {
      return this.unavailable(`read the backlog of ${project}`, error);
    }
  }

  /**
   * The provider state of the given merge requests, each with the
   * release that shipped it when one covers the merge. A merge request
   * the provider no longer has (404) is reported as not merged — a stale
   * lifecycle row, not a page failure. Any other read failure makes the
   * whole result unavailable.
   */
  async outcomes(project: string, mrNumbers: number[]): Promise<OutcomesResult> {
    const resolved = await this.resolve(project);
    if (resolved.status === 'not-configured') {
      return { status: 'not-configured', message: NOT_CONFIGURED_MESSAGE };
    }
    if (resolved.status === 'unreadable') {
      return { status: 'unavailable', message: UNAVAILABLE_MESSAGE };
    }

    const distinct = [...new Set(mrNumbers.filter((number) => Number.isInteger(number) && number > 0))];
    if (distinct.length === 0) {
      return { status: 'ok', outcomes: [] };
    }

    const coordinates = resolved.coordinates;
    try {
      const defaultBranch = await this.defaultBranch(coordinates);
      const releases = await this.releases(coordinates);
      const outcomes = await Promise.all(
        distinct.map((number) => this.mergeOutcome(coordinates, number, releases, defaultBranch)),
      );
      return { status: 'ok', outcomes };
    } catch (error) {
      return this.unavailable(`read merge outcomes of ${project}`, error);
    }
  }

  /** Resolves the provider coordinates a project's backlog is read from. */
  private async resolve(project: string): Promise<ResolvedConfig> {
    const entry = await this.watchedConfig.entry(project);
    if (entry.status === 'error') {
      this.logger.warn(`Could not read the watched config for ${project}: ${entry.message}`);
      return { status: 'unreadable' };
    }
    if (entry.status === 'missing') {
      // The controller settles membership before the read; a repository
      // that went missing in between is read as a failure, not a 404.
      this.logger.warn(`Watched entry for ${project} disappeared before its backlog was read.`);
      return { status: 'unreadable' };
    }
    const coordinates = coordinatesOf(entry.entry.url);
    if (!coordinates) {
      return { status: 'not-configured' };
    }
    if (entry.entry.token) {
      coordinates.token = entry.entry.token;
    }
    return { status: 'configured', coordinates };
  }

  /** The repository's default branch, named by the provider. */
  private async defaultBranch(coordinates: Coordinates): Promise<string> {
    const response = await this.request(coordinates, `repos/${coordinates.repo}`, {});
    if (response.status !== 'ok') {
      throw new ProviderReadError(`repository details: ${response.status}`);
    }
    const branch = field(response.body, 'default_branch');
    if (typeof branch !== 'string' || branch === '') {
      throw new ProviderReadError('repository details carry no default branch');
    }
    return branch;
  }

  /** The repository's open merge requests, as the provider lists them. */
  private async openPulls(coordinates: Coordinates): Promise<unknown[]> {
    const response = await this.request(coordinates, `repos/${coordinates.repo}/pulls`, {
      state: 'open',
      limit: String(OPEN_PULLS_LIMIT),
    });
    if (response.status !== 'ok' || !Array.isArray(response.body)) {
      throw new ProviderReadError(`open merge requests: ${response.status}`);
    }
    return response.body;
  }

  /** The repository's published, non-draft releases, newest first. */
  private async releases(coordinates: Coordinates): Promise<ProviderRelease[]> {
    const response = await this.request(coordinates, `repos/${coordinates.repo}/releases`, {
      limit: String(RELEASES_LIMIT),
    });
    if (response.status !== 'ok' || !Array.isArray(response.body)) {
      throw new ProviderReadError(`releases: ${response.status}`);
    }
    const releases: ProviderRelease[] = [];
    for (const entry of response.body) {
      if (field(entry, 'draft') === true) {
        continue;
      }
      const tagName = text(field(entry, 'tag_name'));
      const publishedAt = asDate(field(entry, 'published_at'));
      if (tagName === null || publishedAt === null) {
        continue;
      }
      releases.push({
        tagName,
        url: safeHttpUrl(field(entry, 'html_url')),
        targetCommitish: text(field(entry, 'target_commitish')) ?? '',
        publishedAt,
      });
    }
    releases.sort((a, b) => b.publishedAt.getTime() - a.publishedAt.getTime());
    return releases;
  }

  /**
   * One merge request's provider state. Merged comes only from the
   * provider's `merged` flag; released comes from a published release
   * cut from the merge request's base branch after the merge.
   *
   * The release coverage assumes a release is cut from a branch's current
   * history without history rewrites: a release targeting the merge's
   * base branch and published after the merge is taken to ship it. Only the
   * provider's newest release page is read, so a merge older than that
   * window stays merged.
   */
  private async mergeOutcome(
    coordinates: Coordinates,
    mrNumber: number,
    releases: ProviderRelease[],
    defaultBranch: string,
  ): Promise<MergeOutcome> {
    const response = await this.request(
      coordinates,
      `repos/${coordinates.repo}/pulls/${mrNumber}`,
      {},
    );
    if (response.status === 'not-found') {
      return {
        mrNumber,
        merged: false,
        mergedAt: null,
        mergeCommitSha: null,
        baseRef: null,
        url: null,
        release: null,
      };
    }
    if (response.status !== 'ok') {
      throw new ProviderReadError(`merge request ${mrNumber}: ${response.status}`);
    }

    const merged = field(response.body, 'merged') === true;
    const mergedAt = merged ? asDate(field(response.body, 'merged_at')) : null;
    const baseRef = text(field(field(response.body, 'base'), 'ref'));
    return {
      mrNumber,
      merged,
      mergedAt,
      mergeCommitSha: text(field(response.body, 'merge_commit_sha')),
      baseRef,
      url: safeHttpUrl(field(response.body, 'html_url')),
      release: merged && mergedAt ? releaseCovering(releases, baseRef, mergedAt, defaultBranch) : null,
    };
  }

  /**
   * Every backlog item on one ref: the `backlog/tasks` listing's markdown
   * files, each fetched and parsed. A ref without the directory has no
   * items — an empty result, not a failure.
   */
  private async itemsOn(coordinates: Coordinates, ref: string): Promise<ParsedItem[]> {
    const response = await this.request(
      coordinates,
      `repos/${coordinates.repo}/contents/${encodePath(BACKLOG_DIR)}`,
      { ref },
    );
    if (response.status === 'not-found') {
      return [];
    }
    if (response.status !== 'ok' || !Array.isArray(response.body)) {
      throw new ProviderReadError(`backlog listing on ${ref}: ${response.status}`);
    }

    const files = response.body
      .map((entry) => ({ entry, path: field(entry, 'path') }))
      .filter(
        (file): file is { entry: unknown; path: string } =>
          field(file.entry, 'type') === 'file' &&
          typeof file.path === 'string' &&
          file.path.endsWith('.md'),
      );

    const contents = await Promise.all(
      files.map((file) => this.fileContent(coordinates, file.path, ref)),
    );
    return files.map((file, index) =>
      parseItem(file.path, safeHttpUrl(field(file.entry, 'html_url')), contents[index]),
    );
  }

  /** One file's decoded content on a ref. */
  private async fileContent(
    coordinates: Coordinates,
    path: string,
    ref: string,
  ): Promise<string> {
    const response = await this.request(
      coordinates,
      `repos/${coordinates.repo}/contents/${encodePath(path)}`,
      { ref },
    );
    if (response.status !== 'ok') {
      throw new ProviderReadError(`file ${path} on ${ref}: ${response.status}`);
    }
    const content = field(response.body, 'content');
    if (typeof content !== 'string') {
      throw new ProviderReadError(`file ${path} on ${ref} carries no content`);
    }
    return Buffer.from(content.replace(/\s+/g, ''), 'base64').toString('utf8');
  }

  /**
   * One provider API request. The token travels only in the
   * Authorization header; failures are logged without the response body,
   * which a provider error could put anything into.
   */
  private async request(
    coordinates: Coordinates,
    path: string,
    query: Record<string, string>,
  ): Promise<ApiResponse> {
    const url = new URL(`${coordinates.apiBase}/${path}`);
    for (const [name, value] of Object.entries(query)) {
      url.searchParams.set(name, value);
    }

    let response: Response;
    try {
      response = await fetch(url, {
        headers: {
          Accept: 'application/json',
          ...(coordinates.token
            ? { Authorization: `token ${coordinates.token}` }
            : {}),
        },
        signal: AbortSignal.timeout(REQUEST_TIMEOUT_MS),
      });
    } catch (error) {
      this.logger.warn(
        `Provider request ${url.origin}${url.pathname} did not complete: ${
          error instanceof Error ? error.message : String(error)
        }`,
      );
      return { status: 'error' };
    }

    if (response.status === 404) {
      await response.body?.cancel().catch(() => undefined);
      return { status: 'not-found' };
    }
    if (!response.ok) {
      this.logger.warn(
        `Provider answered HTTP ${response.status} for ${url.origin}${url.pathname}.`,
      );
      await response.body?.cancel().catch(() => undefined);
      return { status: 'error' };
    }

    try {
      return { status: 'ok', body: (await response.json()) as unknown };
    } catch (error) {
      this.logger.warn(
        `Provider response from ${url.origin}${url.pathname} was not JSON: ${
          error instanceof Error ? error.message : String(error)
        }`,
      );
      return { status: 'error' };
    }
  }

  /** Maps a failed read to the unavailable page state, logging the cause. */
  private unavailable(action: string, error: unknown): {
    status: 'unavailable';
    message: string;
  } {
    this.logger.warn(
      `Could not ${action}: ${error instanceof Error ? error.message : String(error)}`,
    );
    return { status: 'unavailable', message: UNAVAILABLE_MESSAGE };
  }
}

/** The typed fields the pull listing is read through. */
function pullNumber(pull: unknown): number {
  const number = field(pull, 'number');
  return typeof number === 'number' ? number : 0;
}

function pullHtmlUrl(pull: unknown): string | null {
  const url = field(pull, 'html_url');
  return typeof url === 'string' ? url : null;
}

function pullHeadRef(pull: unknown): string | null {
  const head = field(pull, 'head');
  const ref = field(head, 'ref');
  return typeof ref === 'string' && ref !== '' ? ref : null;
}

/** Reads one property of an object the provider sent, or undefined. */
function field(value: unknown, name: string): unknown {
  if (typeof value !== 'object' || value === null || Array.isArray(value)) {
    return undefined;
  }
  return (value as Record<string, unknown>)[name];
}

/** One provider value as trimmed text, or null when it is not one. */
function text(value: unknown): string | null {
  if (typeof value !== 'string') {
    return null;
  }
  const trimmed = value.trim();
  return trimmed === '' ? null : trimmed;
}

/** One provider timestamp as a Date, or null when absent or unparseable. */
function asDate(value: unknown): Date | null {
  if (typeof value !== 'string' || value.trim() === '') {
    return null;
  }
  const parsed = new Date(value);
  return Number.isNaN(parsed.getTime()) ? null : parsed;
}

/**
 * The first release that shipped a merge: a published release cut from
 * the merge request's base branch (an empty target means the default
 * branch) at or after the merge. Null when no release covers it.
 */
function releaseCovering(
  releases: ProviderRelease[],
  baseRef: string | null,
  mergedAt: Date,
  defaultBranch: string,
): ProviderRelease | null {
  if (baseRef === null) {
    return null;
  }
  const covering = releases
    .filter(
      (release) =>
        (release.targetCommitish === '' ? defaultBranch : release.targetCommitish) === baseRef &&
        release.publishedAt.getTime() >= mergedAt.getTime(),
    )
    .sort((a, b) => a.publishedAt.getTime() - b.publishedAt.getTime());
  return covering[0] ?? null;
}

/**
 * Resolves the provider coordinates from a repository URL: the last two
 * path segments name the repository (owner/name, as the installer
 * records them), everything before names the instance — including
 * instances serving under a subpath.
 */
export function coordinatesOf(rawUrl: string | undefined): Coordinates | null {
  if (!rawUrl) {
    return null;
  }
  let url: URL;
  try {
    url = new URL(rawUrl.trim());
  } catch {
    return null;
  }
  if (url.protocol !== 'http:' && url.protocol !== 'https:') {
    return null;
  }

  const segments = url.pathname.split('/').filter((segment) => segment !== '');
  let name = segments.pop() ?? '';
  if (name.endsWith('.git')) {
    name = name.slice(0, -'.git'.length);
  }
  const owner = segments.pop() ?? '';
  if (!isRepositorySegment(owner) || !isRepositorySegment(name)) {
    return null;
  }
  const base = `${url.origin}${segments.length > 0 ? `/${segments.join('/')}` : ''}`;
  return { apiBase: `${base}/api/v1`, repo: `${owner}/${name}` };
}

/** Reports whether a path segment is a usable repository name segment. */
function isRepositorySegment(segment: string): boolean {
  return (
    segment !== '' &&
    segment !== '.' &&
    segment !== '..' &&
    /^[A-Za-z0-9._-]+$/.test(segment)
  );
}

/** Encodes a repository path for a URL path, segment by segment. */
function encodePath(path: string): string {
  return path
    .split('/')
    .map((segment) => encodeURIComponent(segment))
    .join('/');
}

/** Reports whether value is an absolute http(s) URL a page may link to. */
function safeHttpUrl(value: unknown): string | null {
  if (typeof value !== 'string' || value === '') {
    return null;
  }
  try {
    const url = new URL(value);
    return url.protocol === 'http:' || url.protocol === 'https:' ? url.toString() : null;
  } catch {
    return null;
  }
}

/** Parses one backlog file into its display form. */
function parseItem(path: string, url: string | null, content: string): ParsedItem {
  const meta = parseFrontmatter(content);
  return {
    // The frontmatter type decides, as src/internal/worker/backlog
    // classifies: "task" is a task, anything else a story.
    kind: meta.type?.toLowerCase() === 'task' ? 'task' : 'story',
    id: meta.id,
    title: meta.title ?? fileStem(path),
    parentId: meta.parentId,
    url,
  };
}

/** The backlog fields the classification, story join, and display read. */
interface Frontmatter {
  id: string | null;
  title: string | null;
  type: string | null;
  parentId: string | null;
}

/**
 * Parses a backlog file's frontmatter: the YAML lines between the
 * opening and closing `---` lines, as backlog.FrontmatterBlock reads
 * them. A file without parseable frontmatter yields empty fields; the
 * caller falls back to the file name.
 */
function parseFrontmatter(content: string): Frontmatter {
  const block = frontmatterBlock(content);
  if (block === null) {
    return { id: null, title: null, type: null, parentId: null };
  }
  let parsed: unknown;
  try {
    parsed = loadYaml(block);
  } catch {
    return { id: null, title: null, type: null, parentId: null };
  }
  if (typeof parsed !== 'object' || parsed === null || Array.isArray(parsed)) {
    return { id: null, title: null, type: null, parentId: null };
  }
  const record = parsed as Record<string, unknown>;
  return {
    id: frontmatterText(record.id),
    title: frontmatterText(record.title),
    type: frontmatterText(record.type),
    parentId: frontmatterText(record.parent_task_id),
  };
}

/** One frontmatter value as trimmed text, or null when it is not one. */
function frontmatterText(value: unknown): string | null {
  if (typeof value !== 'string') {
    return null;
  }
  const text = value.trim();
  return text === '' ? null : text;
}

/**
 * Returns a backlog file's YAML frontmatter block, or null when the
 * content has none. Mirrors backlog.FrontmatterBlock: the block sits
 * between the opening and closing `---` lines.
 */
function frontmatterBlock(content: string): string | null {
  const lines = content.replace(/^[ \t\r\n]+/, '').split('\n');
  if (lines.length < 2 || lines[0].replace(/\r$/, '') !== '---') {
    return null;
  }
  for (let i = 1; i < lines.length; i++) {
    if (lines[i].replace(/\r$/, '') === '---') {
      return lines.slice(1, i).join('\n');
    }
  }
  return null;
}

/** A backlog file's base name without directory or .md extension. */
function fileStem(path: string): string {
  const base = path.slice(path.lastIndexOf('/') + 1);
  return base.endsWith('.md') ? base.slice(0, -'.md'.length) : base;
}
