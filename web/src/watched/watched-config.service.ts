import { Inject, Injectable } from '@nestjs/common';
import { readFile } from 'node:fs/promises';
import { loadAll } from 'js-yaml';
import { WATCHED_CONFIG_PATH } from '../config.js';

/**
 * One watched repository, reduced to what the page may display.
 *
 * The config entries also carry webhook secrets and access tokens. They
 * stop at this boundary: the display model never carries them, so a
 * template cannot render them by accident.
 */
export interface WatchedRepository {
  project: string;
  /** The repository's web address, when its entry provides one. */
  url?: string;
}

/**
 * One watched repository's provider coordinates, for server-side provider
 * reads (the repository backlog) — never for a rendered page. The access
 * token travels from here to the provider reader only; a template that
 * receives a WatchedRepository cannot show it.
 */
export interface WatchedRepositoryEntry {
  project: string;
  /** The repository's web address, when its entry provides one. */
  url?: string;
  /** The repository's provider access token, when its entry provides one. */
  token?: string;
}

/** The page states the watched-repositories config can produce. */
export type WatchedConfigResult =
  | { status: 'ok'; repositories: WatchedRepository[] }
  | { status: 'empty' }
  | { status: 'error'; message: string };

type ParseResult =
  | { repositories: WatchedRepositoryEntry[] }
  | { error: string };

/** The entry read for one project: found, missing, or a broken config. */
export type WatchedEntryResult =
  | { status: 'ok'; entry: WatchedRepositoryEntry }
  | { status: 'missing' }
  | { status: 'error'; message: string };

/**
 * Reads the declarative watched-repositories config the listener uses.
 *
 * The file shape is owned by `src/internal/configstore/file.go`: a YAML
 * mapping with a `repos` list, each entry carrying a `project`, a `secret`,
 * and an optional `token` and `url`. This service validates the same
 * required fields so the page shows the same repository set the listener
 * accepts. The page model keeps only the project name and URL; the access
 * token leaves this service only through entry(), for server-side
 * provider reads.
 */
@Injectable()
export class WatchedConfigService {
  constructor(
    @Inject(WATCHED_CONFIG_PATH) private readonly configPath: string,
  ) {}

  /** The config file the page is reading, for error context. */
  get path(): string {
    return this.configPath;
  }

  /** Loads the watched repositories, mapping failures to a page state. */
  async load(): Promise<WatchedConfigResult> {
    const parsed = await this.parse();
    if ('error' in parsed) {
      return { status: 'error', message: parsed.error };
    }
    if (parsed.repositories.length === 0) {
      return { status: 'empty' };
    }
    return {
      status: 'ok',
      repositories: parsed.repositories.map(({ project, url }) =>
        url ? { project, url } : { project },
      ),
    };
  }

  /**
   * Reads one watched repository's provider coordinates for a
   * server-side provider read. The result carries the entry's access
   * token; callers must keep it out of every page, response, and log.
   */
  async entry(project: string): Promise<WatchedEntryResult> {
    const parsed = await this.parse();
    if ('error' in parsed) {
      return { status: 'error', message: parsed.error };
    }
    const entry = parsed.repositories.find(
      (repository) => repository.project === project,
    );
    if (!entry) {
      return { status: 'missing' };
    }
    return { status: 'ok', entry };
  }

  /** Reads and validates the config file, keeping every display-safe field. */
  private async parse(): Promise<ParseResult> {
    let content: string;
    try {
      content = await readFile(this.configPath, 'utf8');
    } catch (error) {
      return {
        error: `Could not read the watched-repositories config: ${messageOf(error)}`,
      };
    }

    let documents: unknown[];
    try {
      documents = loadAll(content);
    } catch (error) {
      return {
        error: `Could not parse the watched-repositories config: ${parseErrorMessage(error)}`,
      };
    }

    // An empty file, or one holding only comments or a document marker, is
    // no watched repositories — the listener store reads it the same way.
    return parseRepositories(documents[0]);
  }
}

/**
 * Validates the config document and keeps the display-safe fields plus
 * the provider access token.
 *
 * Required fields mirror the listener's config store: every entry needs a
 * non-empty project and webhook secret, and projects must be unique. All
 * problems are reported together, as the listener does.
 */
function parseRepositories(document: unknown): ParseResult {
  if (document === null || document === undefined) {
    return { repositories: [] };
  }
  if (typeof document !== 'object' || Array.isArray(document)) {
    return { error: 'The watched-repositories config must be a mapping with a "repos" list.' };
  }

  const repos = (document as Record<string, unknown>).repos;
  if (repos === null || repos === undefined) {
    return { repositories: [] };
  }
  if (!Array.isArray(repos)) {
    return { error: 'The watched-repositories config "repos" field must be a list.' };
  }

  const repositories: WatchedRepositoryEntry[] = [];
  const seen = new Set<string>();
  const errors: string[] = [];

  repos.forEach((entry, index) => {
    if (entry === null || typeof entry !== 'object' || Array.isArray(entry)) {
      errors.push(`repos[${index}]: must be a mapping`);
      return;
    }

    const record = entry as Record<string, unknown>;
    const project = record.project;
    if (typeof project !== 'string' || project === '') {
      errors.push(`repos[${index}]: project is required`);
      return;
    }
    if (typeof record.secret !== 'string' || record.secret === '') {
      errors.push(`repos[${index}] (${project}): webhook secret is required`);
      return;
    }
    if (seen.has(project)) {
      errors.push(`repos[${index}] (${project}): project is declared more than once`);
      return;
    }

    let url: string | undefined;
    if (record.url !== undefined && record.url !== null && record.url !== '') {
      if (typeof record.url !== 'string' || !isWebURL(record.url)) {
        errors.push(`repos[${index}] (${project}): repository url must be an absolute http(s) URL`);
        return;
      }
      url = record.url;
    }

    seen.add(project);
    const repository: WatchedRepositoryEntry = { project };
    if (url) {
      repository.url = url;
    }
    if (typeof record.token === 'string' && record.token !== '') {
      repository.token = record.token;
    }
    repositories.push(repository);
  });

  if (errors.length > 0) {
    return { error: errors.join('; ') };
  }
  return { repositories };
}

function messageOf(error: unknown): string {
  return error instanceof Error ? error.message : String(error);
}

/** Reports whether value is an absolute http(s) URL a page may link to. */
function isWebURL(value: string): boolean {
  try {
    const url = new URL(value);
    return url.protocol === 'http:' || url.protocol === 'https:';
  } catch {
    return false;
  }
}

/**
 * Builds a parse error that names the problem and its position.
 *
 * js-yaml's `message` quotes the surrounding source lines, which can
 * include webhook secrets and access tokens. Only the reason and the
 * line/column are safe to show.
 */
function parseErrorMessage(error: unknown): string {
  if (error && typeof error === 'object') {
    const { reason, mark } = error as {
      reason?: unknown;
      mark?: { line?: unknown; column?: unknown };
    };
    if (typeof reason === 'string') {
      const line = typeof mark?.line === 'number' ? mark.line + 1 : undefined;
      const column = typeof mark?.column === 'number' ? mark.column + 1 : undefined;
      if (line !== undefined && column !== undefined) {
        return `${reason} (line ${line}, column ${column})`;
      }
      return reason;
    }
  }
  return 'the file is not valid YAML';
}
