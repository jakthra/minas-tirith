import { Controller, Get, Render } from '@nestjs/common';
import { WatchedConfigService } from './watched-config.service.js';

@Controller()
export class WatchedController {
  constructor(private readonly watchedConfig: WatchedConfigService) {}

  @Get()
  @Render('watched')
  async watched() {
    const result = await this.watchedConfig.load();
    return { ...result, configPath: this.watchedConfig.path };
  }
}
