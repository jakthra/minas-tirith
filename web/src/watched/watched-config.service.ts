import { Inject, Injectable } from '@nestjs/common';
import { readFile } from 'node:fs/promises';
import { loadAll } from 'js-yaml';
import { WATCHED_CONFIG_PATH } from '../config.js';

/**
 * One watched repository, reduced to what the page may display.
 *
 * The config entries also carry webhook secrets and access tokens. They
 * stop at this boundary: the service never puts them in a result, so a
 * template cannot render them by accident.
 */
export interface WatchedRepository {
  project: string;
}

/** The page states the watched-repositories config can produce. */
export type WatchedConfigResult =
  | { status: 'ok'; repositories: WatchedRepository[] }
  | { status: 'empty' }
  | { status: 'error'; message: string };

type ParseResult =
  | { repositories: WatchedRepository[] }
  | { error: string };

/**
 * Reads the declarative watched-repositories config the listener uses.
 *
 * The file shape is owned by `src/internal/configstore/file.go`: a YAML
 * mapping with a `repos` list, each entry carrying a `project`, a `secret`,
 * and an optional `token`. This service validates the same required fields
 * so the page shows the same repository set the listener accepts, but it
 * keeps only the project name.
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
    let content: string;
    try {
      content = await readFile(this.configPath, 'utf8');
    } catch (error) {
      return {
        status: 'error',
        message: `Could not read the watched-repositories config: ${messageOf(error)}`,
      };
    }

    let documents: unknown[];
    try {
      documents = loadAll(content);
    } catch (error) {
      return {
        status: 'error',
        message: `Could not parse the watched-repositories config: ${parseErrorMessage(error)}`,
      };
    }

    // An empty file, or one holding only comments or a document marker, is
    // no watched repositories — the listener store reads it the same way.
    const parsed = parseRepositories(documents[0]);
    if ('error' in parsed) {
      return { status: 'error', message: parsed.error };
    }
    if (parsed.repositories.length === 0) {
      return { status: 'empty' };
    }
    return { status: 'ok', repositories: parsed.repositories };
  }
}

/**
 * Validates the config document and keeps only display-safe fields.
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

  const repositories: WatchedRepository[] = [];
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

    seen.add(project);
    repositories.push({ project });
  });

  if (errors.length > 0) {
    return { error: errors.join('; ') };
  }
  return { repositories };
}

function messageOf(error: unknown): string {
  return error instanceof Error ? error.message : String(error);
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
