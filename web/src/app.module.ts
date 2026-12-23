import { Module } from '@nestjs/common';
import {
  listenerURL,
  LISTENER_URL,
  onboardBinPath,
  ONBOARD_BIN,
  postgresDsn,
  POSTGRES_DSN,
  watchedConfigPath,
  WATCHED_CONFIG_PATH,
} from './config.js';
import { LifecycleStateService } from './lifecycle/lifecycle-state.service.js';
import {
  createLifecyclePool,
  LIFECYCLE_POOL,
} from './lifecycle/lifecycle-pool.js';
import { RepositoryController } from './repositories/repository.controller.js';
import { ProviderBacklogService } from './repositories/provider-backlog.service.js';
import { ServiceStatusService } from './services/service-status.service.js';
import { OnboardingService } from './watched/onboarding.service.js';
import {
  ONBOARD_RUNNER,
  ProcessOnboardRunner,
} from './watched/onboard-runner.js';
import { WatchedConfigService } from './watched/watched-config.service.js';
import { WatchedController } from './watched/watched.controller.js';

@Module({
  controllers: [WatchedController, RepositoryController],
  providers: [
    WatchedConfigService,
    LifecycleStateService,
    ServiceStatusService,
    OnboardingService,
    ProviderBacklogService,
    { provide: WATCHED_CONFIG_PATH, useFactory: watchedConfigPath },
    { provide: POSTGRES_DSN, useFactory: postgresDsn },
    { provide: LISTENER_URL, useFactory: listenerURL },
    { provide: ONBOARD_BIN, useFactory: onboardBinPath },
    {
      provide: ONBOARD_RUNNER,
      inject: [ONBOARD_BIN],
      useFactory: (binaryPath: string) => new ProcessOnboardRunner(binaryPath),
    },
    {
      provide: LIFECYCLE_POOL,
      inject: [POSTGRES_DSN],
      useFactory: createLifecyclePool,
    },
  ],
})
export class AppModule {}
