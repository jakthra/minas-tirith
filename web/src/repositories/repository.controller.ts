import { Controller, Get, Param, Render, Res } from '@nestjs/common';
import type { Response } from 'express';
import {
  presentImplementation,
  statusSummary,
  relativeTime,
} from '../lifecycle/lifecycle-status.js';
import { LifecycleStateService } from '../lifecycle/lifecycle-state.service.js';
import { buildNavigation, repositoryHref } from '../navigation/navigation.js';
import { WatchedConfigService } from '../watched/watched-config.service.js';

/**
 * One watched repository's work state.
 *
 * Membership is settled by the watched config before any lifecycle read, so
 * a repository the listener does not watch is a not-found state and its rows
 * are never surfaced. Every state renders a page: an empty repository, an
 * unreachable database, and a broken watched config are page states, not
 * server errors.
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
    @Res({ passthrough: true }) response: Response,
  ) {
    const watched = await this.watchedConfig.load();
    const page = {
      project,
      href: repositoryHref(project),
      active: 'repository',
      activeRepository: project,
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
