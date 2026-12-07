// Generates a GitHub Actions Job Summary table for Playwright verification screenshots.
import fs from 'node:fs';
import path from 'node:path';

const summaryPath = process.env.GITHUB_STEP_SUMMARY;
const screenshotsRoot = path.resolve(process.cwd(), 'screenshots');

if (!fs.existsSync(screenshotsRoot)) {
  console.log('No screenshots directory found; skipping summary.');
  process.exit(0);
}

const browsers = fs
  .readdirSync(screenshotsRoot, { withFileTypes: true })
  .filter((d) => d.isDirectory())
  .map((d) => d.name)
  .sort();

const lines = [
  '## PWA Visual Verification Screenshots',
  '',
  'Download the **`pwa-screenshots`** artifact from this workflow run to inspect full-resolution mobile renders.',
  '',
  '| Browser / Viewport | Screen | Size |',
  '| :--- | :--- | ---: |',
];

let total = 0;
for (const browser of browsers) {
  const dir = path.join(screenshotsRoot, browser);
  const files = fs
    .readdirSync(dir)
    .filter((f) => f.endsWith('.png'))
    .sort();
  for (const file of files) {
    const kb = (fs.statSync(path.join(dir, file)).size / 1024).toFixed(1);
    lines.push(`| \`${browser}\` | \`${file}\` | ${kb} KB |`);
    total++;
  }
}

lines.push('', `**Total:** ${total} screenshot(s) across ${browsers.length} mobile viewport(s).`, '');

const markdown = lines.join('\n');
if (summaryPath) {
  fs.appendFileSync(summaryPath, markdown + '\n', 'utf8');
  console.log(`Wrote ${total} screenshot entries to GITHUB_STEP_SUMMARY.`);
} else {
  console.log(markdown);
}
