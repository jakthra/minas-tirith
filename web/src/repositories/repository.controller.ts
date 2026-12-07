import { Controller, Get, Param, Query, Render, Res } from '@nestjs/common';
import type { Response } from 'express';
import {
  presentImplementation,
  statusSummary,
  relativeTime,
} from '../lifecycle/lifecycle-status.js';
import { LifecycleStateService } from '../lifecycle/lifecycle-state.service.js';
import { buildNavigation, repositoryHref } from '../navigation/navigation.js';
import { WatchedConfigService } from '../watched/watched-config.service.js';

/** The sections the per-repository page presents, in display order. */
const REPOSITORY_TABS = ['requirements', 'tasks', 'implementation', 'merged', 'released'] as const;

type RepositoryTab = (typeof REPOSITORY_TABS)[number];

const TAB_LABELS: Record<RepositoryTab, string> = {
  requirements: 'Requirements',
  tasks: 'Tasks',
  implementation: 'Implementation',
  merged: 'Merged',
  released: 'Released',
};

interface TabLink {
  key: RepositoryTab;
  label: string;
  href: string;
}

/** Keeps only a known tab; anything else, including absent, is implementation. */
function normalizeTab(value: string | undefined): RepositoryTab {
  return REPOSITORY_TABS.includes(value as RepositoryTab)
    ? (value as RepositoryTab)
    : 'implementation';
}

/** Server-rendered links, so tabs work without client JavaScript. */
function tabLinks(project: string): TabLink[] {
  const base = repositoryHref(project);
  return REPOSITORY_TABS.map((key) => ({
    key,
    label: TAB_LABELS[key],
    href: key === 'implementation' ? base : `${base}?tab=${key}`,
  }));
}

/**
 * One watched repository's work state, split into requirements, tasks,
 * implementation, merged, and released tabs.
 *
 * Membership is settled by the watched config before any lifecycle read, so
 * a repository the listener does not watch is a not-found state and its rows
 * are never surfaced. Every state renders a page: an empty repository, an
 * unreachable database, and a broken watched config are page states, not
 * server errors. Requirements, tasks, merged, and released are reserved empty
 * tabs; they read the summary needed for the sidebar but never the
 * implementation rows.
 */
@Controller('repositories')
export class RepositoryController {
  constructor(
    private readonly watchedConfig: WatchedConfigService,
    private readonly lifecycle: LifecycleStateService,
  ) {}

  @Get(':project')
  @Render('repository')
  async repository(
    @Param('project') project: string,
    @Query('tab') tab: string | undefined,
    @Res({ passthrough: true }) response: Response,
  ) {
    const activeTab = normalizeTab(tab);
    const watched = await this.watchedConfig.load();
    const page = {
      project,
      href: repositoryHref(project),
      active: 'repository',
      activeRepository: project,
      tabs: tabLinks(project),
      activeTab,
    };

    if (watched.status === 'error') {
      return {
        ...page,
        nav: buildNavigation([], null),
        status: 'config-error',
        message: watched.message,
      };
    }

    const watchedProjects =
      watched.status === 'ok' ? watched.repositories.map((repository) => repository.project) : [];
    if (!watchedProjects.includes(project)) {
      response.status(404);
      return { ...page, nav: buildNavigation([], null), status: 'not-found' };
    }

    if (activeTab !== 'implementation') {
      const summariesResult = await this.lifecycle.summaries(watchedProjects);
      return {
        ...page,
        nav: buildNavigation(
          watchedProjects,
          summariesResult.status === 'ok' ? summariesResult.summaries : null,
        ),
        status: 'empty-tab',
      };
    }

    const now = new Date();
    const [summariesResult, implementationsResult] = await Promise.all([
      this.lifecycle.summaries(watchedProjects),
      this.lifecycle.implementations(project),
    ]);

    const nav = buildNavigation(
      watchedProjects,
      summariesResult.status === 'ok' ? summariesResult.summaries : null,
    );

    if (summariesResult.status === 'unavailable') {
      return { ...page, nav, status: 'unavailable', message: summariesResult.message };
    }
    if (implementationsResult.status === 'unavailable') {
      return { ...page, nav, status: 'unavailable', message: implementationsResult.message };
    }

    const summary = summariesResult.summaries.find((entry) => entry.project === project)!;
    return {
      ...page,
      nav,
      status: 'ok',
      summary: {
        ...summary,
        lastUpdatedLabel: summary.lastUpdatedAt ? relativeTime(summary.lastUpdatedAt, now) : null,
      },
      statusCounts: statusSummary(summary.counts),
      implementations: implementationsResult.implementations.map((implementation) =>
        presentImplementation(implementation, now),
      ),
    };
  }
}
