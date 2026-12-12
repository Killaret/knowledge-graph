import { dirname, join } from 'node:path';
import { fileURLToPath } from 'node:url';

const __dirname = dirname(fileURLToPath(import.meta.url));
const featureRoot = join(__dirname, 'frontend', 'tests', 'features');

// Default BDD runs are skip-auth (see scripts/run-bdd.cjs). Real-auth features
// tagged with @auth-real must only execute when SKIP_AUTH=false.
const isSkipAuth = process.env.SKIP_AUTH !== 'false';

// Narrowed CI contour (decision 134, temporary until CLOUD-CI-1): when
// CUCUMBER_EXCLUDE_LIVE_STACK=true, scenarios tagged @live-stack — they need
// graph-service/NLP/worker of the isolated test stack — are excluded too.
// Locally and on the future cloud live-stack contour this variable stays unset
// and every scenario runs.
const excludeLiveStack = process.env.CUCUMBER_EXCLUDE_LIVE_STACK === 'true';
const tagFilters = [];
if (isSkipAuth) tagFilters.push('not @auth-real');
if (excludeLiveStack) tagFilters.push('not @live-stack');

export default {
  paths: [join(featureRoot, '**', '*.feature')],
  require: [
    join(featureRoot, 'support', 'world.ts'),
    join(featureRoot, 'support', 'hooks.ts'),
    join(featureRoot, 'step_definitions', '**', '*.ts')
  ],
  import: ['tsx'],
  format: ['progress'],
  publishQuiet: true,
  tags: tagFilters.join(' and ')
};
