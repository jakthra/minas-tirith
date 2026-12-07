import { Controller, Get, Render } from '@nestjs/common';
import { relativeTime, statusSummary } from '../lifecycle/lifecycle-status.js';
import { LifecycleStateService } from '../lifecycle/lifecycle-state.service.js';
import { buildNavigation, repositoryHref } from '../navigation/navigation.js';
import { WatchedConfigService } from './watched-config.service.js';

@Controller()
export class WatchedController {
  constructor(
    private readonly watchedConfig: WatchedConfigService,
    private readonly lifecycle: LifecycleStateService,
  ) {}

  @Get()
  @Render('watched')
  async watched() {
    const result = await this.watchedConfig.load();
    if (result.status !== 'ok') {
      return { ...result, configPath: this.watchedConfig.path, nav: buildNavigation([], null) };
    }

    const projects = result.repositories.map((repository) => repository.project);
    const summaries = await this.lifecycle.summaries(projects);
    const now = new Date();
    const summariesByProject =
      summaries.status === 'ok'
        ? new Map(summaries.summaries.map((summary) => [summary.project, summary]))
        : null;
    const repositories = projects.map((project) => {
      const summary = summariesByProject?.get(project);
      return {
        project,
        href: repositoryHref(project),
        statusCounts: summary ? statusSummary(summary.counts) : [],
        total: summary?.total ?? 0,
        lastUpdatedLabel:
          summary?.lastUpdatedAt ? relativeTime(summary.lastUpdatedAt, now) : null,
      };
    });

    return {
      status: 'ok',
      repositories,
      configPath: this.watchedConfig.path,
      nav: buildNavigation(
        projects,
        summaries.status === 'ok' ? summaries.summaries : null,
      ),
      workStateAvailable: summariesByProject !== null,
      workStateMessage: summaries.status === 'unavailable' ? summaries.message : null,
    };
  }
}
