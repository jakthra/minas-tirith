import { Module } from '@nestjs/common';
import {
  postgresDsn,
  POSTGRES_DSN,
  watchedConfigPath,
  WATCHED_CONFIG_PATH,
} from './config.js';
import { LifecycleStateService } from './lifecycle/lifecycle-state.service.js';
import { createLifecyclePool, LIFECYCLE_POOL } from './lifecycle/lifecycle-pool.js';
import { RepositoryController } from './repositories/repository.controller.js';
import { WatchedConfigService } from './watched/watched-config.service.js';
import { WatchedController } from './watched/watched.controller.js';

@Module({
  controllers: [WatchedController, RepositoryController],
  providers: [
    WatchedConfigService,
    LifecycleStateService,
    { provide: WATCHED_CONFIG_PATH, useFactory: watchedConfigPath },
    { provide: POSTGRES_DSN, useFactory: postgresDsn },
    {
      provide: LIFECYCLE_POOL,
      inject: [POSTGRES_DSN],
      useFactory: createLifecyclePool,
    },
  ],
})
export class AppModule {}
