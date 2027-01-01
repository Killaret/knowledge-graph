const fs = require('fs');
const path = require('path');
const { chromium } = require('playwright');

const artifactDir = __dirname;
const creation = JSON.parse(fs.readFileSync(path.join(artifactDir, 'creation-result.json'), 'utf8'));
const token = process.env.OWNER_NOTES_UI_TOKEN;
const baseUrl = process.env.OWNER_NOTES_UI_BASE || 'http://127.0.0.1:3001';
const outputFile = process.env.OWNER_NOTES_UI_OUT || 'ui-check.json';
const screenshotEnabled = process.env.OWNER_NOTES_UI_SCREENSHOT !== '0';

if (!token) {
  throw new Error('OWNER_NOTES_UI_TOKEN is required; it is injected only in memory and never written');
}

const markers = {
  1: 'Правило зависимостей: только внутрь',
  2: 'Bounded Context',
  3: 'DDD-модель — это содержимое внутреннего слоя',
  4: 'Information Expert',
  5: 'Single Responsibility',
  6: 'Circuit Breaker',
  7: 'Вопросы для быстрой проверки чужого кода',
};

(async () => {
  const browser = await chromium.launch({ headless: true });
  const page = await browser.newPage({ viewport: { width: 1280, height: 900 } });
  await page.addInitScript((injected) => {
    window.__ACCESS_TOKEN__ = injected;
  }, token);

  const results = [];
  for (const item of creation.requests.filter((entry) => entry.note_id)) {
    const url = `${baseUrl}/notes/${item.note_id}`;
    const response = await page.goto(url, { waitUntil: 'domcontentloaded', timeout: 30000 });
    await page.waitForLoadState('networkidle', { timeout: 15000 }).catch(() => {});
    await page.waitForSelector('article', { timeout: 15000 }).catch(() => {});
    const bodyText = await page.locator('body').innerText({ timeout: 5000 }).catch(() => '');
    const articleCount = await page.locator('article').count().catch(() => 0);
    const relatedCount = await page.locator('a[href^="/notes/"]').count().catch(() => 0);
    const marker = markers[item.part] || '';
    const result = {
      part: item.part,
      note_id: item.note_id,
      http_status: response ? response.status() : null,
      article_visible: articleCount > 0,
      title_visible: bodyText.includes(item.title),
      content_marker_visible: marker ? bodyText.includes(marker) : false,
      related_note_link_count: relatedCount,
    };
    if (item.part === 1 && screenshotEnabled) {
      const screenshot = path.join(artifactDir, 'ui-note-1-top.png');
      await page.screenshot({ path: screenshot, fullPage: false });
      result.screenshot = 'ui-note-1-top.png';
    }
    results.push(result);
  }

  await browser.close();
  const summary = {
    checked_at: new Date().toISOString(),
    base_url: baseUrl,
    all_notes_readable: results.every((entry) => (
      entry.http_status === 200 && entry.article_visible && entry.title_visible && entry.content_marker_visible
    )),
    results,
  };
  fs.writeFileSync(
    path.join(artifactDir, outputFile),
    JSON.stringify(summary, null, 2) + '\n',
    'utf8',
  );
  console.log(`all_notes_readable=${summary.all_notes_readable} checked=${results.length}`);
  if (!summary.all_notes_readable) {
    process.exitCode = 2;
  }
})().catch((error) => {
  console.error(error && error.message ? error.message : String(error));
  process.exitCode = 1;
});
