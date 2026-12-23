import {
  Body,
  Controller,
  Get,
  Post,
  Query,
  Render,
  Res,
} from '@nestjs/common';
import type { Response } from 'express';
import { relativeTime, statusSummary } from '../lifecycle/lifecycle-status.js';
import { LifecycleStateService } from '../lifecycle/lifecycle-state.service.js';
import { buildNavigation, repositoryHref } from '../navigation/navigation.js';
import { ServiceStatusService } from '../services/service-status.service.js';
import type { AddRepositoryFields } from './repository-form.js';
import { validateAddRepositoryForm } from './repository-form.js';
import { OnboardingService } from './onboarding.service.js';
import { WatchedConfigService } from './watched-config.service.js';

/** A success notice or a failure message shown above the add form. */
interface FormMessage {
  title: string;
  message: string;
}

/** Page state the add flow adds to the watched page. */
interface PageOptions {
  /** The project a successful add created; shown as a banner. */
  addedProject?: string;
  /** Non-secret form values to preserve after a failure. */
  form?: AddRepositoryFields;
  formError?: FormMessage;
  formNotice?: FormMessage;
}

/** The add form's initial values. */
const EMPTY_FORM: AddRepositoryFields = {
  provider: 'forgejo',
  repository: '',
  forgejoUrl: '',
};

@Controller()
export class WatchedController {
  constructor(
    private readonly watchedConfig: WatchedConfigService,
    private readonly lifecycle: LifecycleStateService,
    private readonly serviceStatus: ServiceStatusService,
    private readonly onboarding: OnboardingService,
  ) {}

  @Get()
  @Render('watched')
  async watched(@Query('added') added?: string) {
    return this.page({
      addedProject: typeof added === 'string' ? added : undefined,
    });
  }

  /**
   * Adds a watched repository: validates the form, runs the onboarding
   * helper, then redirects back to the list on success. A failure
   * re-renders the page with the non-secret answers and a readable
   * message; the token is never preserved or echoed.
   */
  @Post()
  async add(
    @Body() body: Record<string, unknown>,
    @Res() response: Response,
  ): Promise<void> {
    const validation = validateAddRepositoryForm(body);
    if (!validation.ok) {
      const model = await this.page({
        form: validation.fields,
        formError: {
          title: 'Check the add-repository form',
          message: validation.error,
        },
      });
      response.status(200).render('watched', model);
      return;
    }

    const result = await this.onboarding.add(validation.value);
    if (result.ok) {
      response.redirect(303, `/?added=${encodeURIComponent(result.project)}`);
      return;
    }

    // Keep the answers that are safe to show; the token is not among them.
    const preserved: AddRepositoryFields = {
      provider: validation.value.provider,
      repository: validation.value.repository,
      forgejoUrl: validation.value.forgejoUrl,
    };
    const model = await this.page({
      form: preserved,
      ...(result.code === 'already_watched'
        ? { formNotice: { title: 'Already watched', message: result.message } }
        : {
            formError: {
              title: 'Could not add the repository',
              message: result.message,
            },
          }),
    });
    response.status(200).render('watched', model);
  }

  /** Builds the watched page model shared by GET and the add flow. */
  private async page(options: PageOptions = {}) {
    const form = options.form ?? EMPTY_FORM;
    const [services, result] = await Promise.all([
      this.serviceStatus.snapshot(),
      this.watchedConfig.load(),
    ]);
    if (result.status !== 'ok') {
      return {
        ...result,
        configPath: this.watchedConfig.path,
        nav: buildNavigation([], null),
        services,
        addedProject: null,
        form,
        formError: options.formError ?? null,
        formNotice: options.formNotice ?? null,
      };
    }

    const projects = result.repositories.map(
      (repository) => repository.project,
    );
    const summaries = await this.lifecycle.summaries(projects);
    const now = new Date();
    const summariesByProject =
      summaries.status === 'ok'
        ? new Map(
            summaries.summaries.map((summary) => [summary.project, summary]),
          )
        : null;
    const repositories = result.repositories.map(({ project, url }) => {
      const summary = summariesByProject?.get(project);
      return {
        project,
        url: url ?? null,
        href: repositoryHref(project),
        statusCounts: summary ? statusSummary(summary.counts) : [],
        total: summary?.total ?? 0,
        lastUpdatedLabel: summary?.lastUpdatedAt
          ? relativeTime(summary.lastUpdatedAt, now)
          : null,
      };
    });

    const addedProject =
      options.addedProject &&
      repositories.some(
        (repository) => repository.project === options.addedProject,
      )
        ? options.addedProject
        : null;

    return {
      status: 'ok',
      repositories,
      missingUrlNote: repositories.some(
        (repository) => repository.url === null,
      ),
      configPath: this.watchedConfig.path,
      nav: buildNavigation(
        projects,
        summaries.status === 'ok' ? summaries.summaries : null,
      ),
      services,
      workStateAvailable: summariesByProject !== null,
      workStateMessage:
        summaries.status === 'unavailable' ? summaries.message : null,
      addedProject,
      form,
      formError: options.formError ?? null,
      formNotice: options.formNotice ?? null,
    };
  }
}
