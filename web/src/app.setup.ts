import type { NestExpressApplication } from '@nestjs/platform-express';
import { join } from 'node:path';

/**
 * Configures the server-rendered views and static assets.
 *
 * The paths resolve relative to this module, so they work from both
 * `web/src/` (development and tests) and `web/dist/` (production build).
 */
export function configureApp(app: NestExpressApplication): void {
  const webRoot = join(import.meta.dirname, '..');
  app.useStaticAssets(join(webRoot, 'public'));
  app.setBaseViewsDir(join(webRoot, 'views'));
  app.setViewEngine('ejs');
}
