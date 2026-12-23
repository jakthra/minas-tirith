import { Controller, Get, Param, Render, Res } from '@nestjs/common';
import type { Response } from 'express';
import { relativeTime } from '../lifecycle/lifecycle-status.js';
import { LifecycleStateService } from '../lifecycle/lifecycle-state.service.js';
import { buildNavigation, repositoryHref } from '../navigation/navigation.js';
import { ServiceStatusService } from '../services/service-status.service.js';
import { WatchedConfigService } from '../watched/watched-config.service.js';
import { ProviderBacklogService } from './provider-backlog.service.js';
import { buildStoryProgress } from './story-progress.js';

/**
 * One watched repository's work, told story by story.
 *
 * Stories are the data points: each section shows a story with the tasks
 * refined from it, and each task's state along the pipeline — not
 * started, implementing, implemented, merged, or released. Stories come
 * from the repository's default branch (with tasks an open refinement
 * merge request proposes); lifecycle rows supply the implementing and
 * implemented detail; the provider's merge-request and release state
 * supplies merged and released. Tasks whose story is missing and
 * lifecycle rows whose task file is gone get their own groups, so no
 * work disappears.
 *
 * Membership is settled by the watched config before any other read, so
 * a repository the listener does not watch is a not-found state and its
 * rows are never surfaced. Every state renders a page: an empty
 * repository, an unreachable database, a missing repository URL, and a
 * broken watched config are page states, not server errors. The model is
 * display-safe; the token and webhook secret never enter it.
 */
@Controller('repositories')
export class RepositoryController {
  constructor(
    private readonly watchedConfig: WatchedConfigService,
    private readonly lifecycle: LifecycleStateService,
    private readonly serviceStatus: ServiceStatusService,
    private readonly providerBacklog: ProviderBacklogService,
  ) {}

  @Get(':project')
  @Render('repository')
  async repository(
    @Param('project') project: string,
    @Res({ passthrough: true }) response: Response,
  ) {
    const [services, watched] = await Promise.all([
      this.serviceStatus.snapshot(),
      this.watchedConfig.load(),
    ]);
    const page = {
      project,
      href: repositoryHref(project),
      active: 'repository',
      activeRepository: project,
      services,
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
    const [summariesResult, overviewResult, implementationsResult] = await Promise.all([
      this.lifecycle.summaries(watchedProjects),
      this.providerBacklog.overview(project),
      this.lifecycle.implementations(project),
    ]);

    const nav = buildNavigation(
      watchedProjects,
      summariesResult.status === 'ok' ? summariesResult.summaries : null,
    );

    if (summariesResult.status === 'unavailable') {
      return { ...page, nav, status: 'unavailable', message: summariesResult.message };
    }
    if (overviewResult.status === 'not-configured') {
      return { ...page, nav, status: 'not-configured', message: overviewResult.message };
    }
    if (overviewResult.status === 'unavailable') {
      return { ...page, nav, status: 'unavailable', message: overviewResult.message };
    }
    if (implementationsResult.status === 'unavailable') {
      return { ...page, nav, status: 'unavailable', message: implementationsResult.message };
    }

    const implementations = implementationsResult.implementations;
    const outcomesResult = await this.providerBacklog.outcomes(
      project,
      implementations.flatMap((implementation) =>
        implementation.mrNumber === null ? [] : [implementation.mrNumber],
      ),
    );
    if (outcomesResult.status === 'not-configured') {
      return { ...page, nav, status: 'not-configured', message: outcomesResult.message };
    }
    if (outcomesResult.status === 'unavailable') {
      return { ...page, nav, status: 'unavailable', message: outcomesResult.message };
    }

    const summary = summariesResult.summaries.find((entry) => entry.project === project)!;
    return {
      ...page,
      nav,
      status: 'ok',
      branch: overviewResult.overview.branch,
      progress: buildStoryProgress({
        stories: overviewResult.overview.stories,
        tasks: overviewResult.overview.tasks,
        implementations,
        outcomes: outcomesResult.outcomes,
        now,
      }),
      summary: {
        ...summary,
        lastUpdatedLabel: summary.lastUpdatedAt ? relativeTime(summary.lastUpdatedAt, now) : null,
      },
    };
  }
}
