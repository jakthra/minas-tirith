import { Module } from '@nestjs/common';
import { watchedConfigPath, WATCHED_CONFIG_PATH } from './config.js';
import { WatchedConfigService } from './watched/watched-config.service.js';
import { WatchedController } from './watched/watched.controller.js';

@Module({
  controllers: [WatchedController],
  providers: [
    WatchedConfigService,
    { provide: WATCHED_CONFIG_PATH, useFactory: watchedConfigPath },
  ],
})
export class AppModule {}
