import type { RepositorySummary } from '../lifecycle/lifecycle-state.service.js';
import {
  summaryBadge,
  type LifecycleBadge,
} from '../lifecycle/lifecycle-status.js';

/** One watched repository as the sidebar and watched list show it. */
export interface NavigationRepository {
  project: string;
  href: string;
  badge: LifecycleBadge;
}

/** The per-page navigation data derived from the watched config and state. */
export interface Navigation {
  repositories: NavigationRepository[];
  /** False when Postgres could not be read; badges are then neutral. */
  workStateAvailable: boolean;
}

/** The page path for a watched project; the project is one route segment. */
export function repositoryHref(project: string): string {
  return `/repositories/${encodeURIComponent(project)}`;
}

/**
 * Builds the sidebar from the watched config — the source of truth for which
 * repositories exist — with lifecycle aggregates as an additive layer. A
 * missing summary (database down, or a project with no rows) is a neutral
 * badge, never a missing repository.
 */
export function buildNavigation(
  projects: string[],
  summaries: RepositorySummary[] | null,
): Navigation {
  const byProject = new Map((summaries ?? []).map((summary) => [summary.project, summary]));
  return {
    repositories: projects.map((project) => ({
      project,
      href: repositoryHref(project),
      badge: summaries ? summaryBadge(byProject.get(project)?.counts ?? {}) : neutralBadge(),
    })),
    workStateAvailable: summaries !== null,
  };
}

function neutralBadge(): LifecycleBadge {
  return { tone: 'unknown', label: 'state unavailable' };
}
