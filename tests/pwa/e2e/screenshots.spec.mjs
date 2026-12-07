import fs from 'node:fs';
import path from 'node:path';
import { test, expect } from '@playwright/test';

const MOCK_HB_URL = `http://127.0.0.1:${process.env.MOCK_HB_PORT || '17745'}`;
const SCREENSHOTS_ROOT = path.resolve(process.cwd(), 'screenshots');

const TINY_JPEG = Buffer.from(
  '/9j/4AAQSkZJRgABAQAAAQABAAD/2wBDAAMCAgMCAgMDAwMEAwMEBQgFBQQEBQoHBwYIDAoMDAsKCwsNDhIQDQ4RDgsLEBYQERMUFRUVDA8XGBYUGBIUFRT/wAALCAABAAEBAREA/8QAFAABAAAAAAAAAAAAAAAAAAAACf/EABQQAQAAAAAAAAAAAAAAAAAAAAD/2gAIAQEAAD8AKp//2Q==',
  'base64'
);

async function saveShot(page, testInfo, filename, opts = {}) {
  const dir = path.join(SCREENSHOTS_ROOT, testInfo.project.name);
  fs.mkdirSync(dir, { recursive: true });
  const target = path.join(dir, filename);
  await page.screenshot({ path: target, fullPage: opts.fullPage ?? true });
  return target;
}

async function switchUiLanguage(page, code) {
  await page.click('#settingsBtn');
  await expect(page.locator('#settingsModal')).toBeVisible();
  await page.selectOption('#uiLanguageSelect', code);
  await page.click('#btnSaveSettings');
  await expect(page.locator('#settingsModal')).toBeHidden();
  await expect(page.locator('html')).toHaveAttribute('lang', code);
}

test.beforeEach(async ({ page, request }) => {
  await request.post(`${MOCK_HB_URL}/__test/reset`);
  // Allow real Tailwind CSS CDN for visual verification screenshots; fall back gracefully if offline
  await page.route('https://cdn.tailwindcss.com/**', async (route) => {
    try {
      await route.continue();
    } catch {
      await route.fulfill({
        status: 200,
        contentType: 'application/javascript',
        body: 'window.tailwind = {}; document.head.appendChild(Object.assign(document.createElement("style"), { textContent: ".hidden{display:none!important;}" }));',
      });
    }
  });
});

test('capture visual verification screenshots across locales and key UI states', async ({
  page,
  request,
}, testInfo) => {
  await page.goto('/', { waitUntil: 'networkidle' });
  await expect(page.locator('#containerType option')).toHaveCount(2);

  // 1. Home screen across all starter locales (en, de, fr, es)
  await saveShot(page, testInfo, '01-home-en.png');

  await switchUiLanguage(page, 'de');
  await saveShot(page, testInfo, '02-home-de.png');

  await switchUiLanguage(page, 'fr');
  await saveShot(page, testInfo, '03-home-fr.png');

  await switchUiLanguage(page, 'es');
  await saveShot(page, testInfo, '04-home-es.png');

  // 2. Settings modal in German (showing unverified-translation notice)
  await switchUiLanguage(page, 'de');
  await page.click('#settingsBtn');
  await expect(page.locator('#uiLanguageNotice')).toBeVisible();
  await saveShot(page, testInfo, '05-settings-modal-de.png', { fullPage: false });
  await page.click('#btnSaveSettings');

  // 3. 703-location searchable combobox open in German
  await request.post(`${MOCK_HB_URL}/__test/seed-many-locations`);
  await page.reload({ waitUntil: 'networkidle' });
  await page.click('#parentLocationSearch');
  await expect(page.locator('#parentLocationDropdown')).toBeVisible();
  await saveShot(page, testInfo, '06-location-combobox-de.png', { fullPage: false });
  await page.keyboard.press('Escape');

  // 4. QR / Barcode scanner modal in German
  await page.evaluate(() => {
    window.Html5Qrcode = class MockHtml5Qrcode {
      async start() { this.isScanning = true; }
      async stop() { this.isScanning = false; }
      async clear() {}
    };
  });
  await page.click('button[aria-label="Scan parent location QR or barcode"]');
  await expect(page.locator('#locationScannerModal')).toBeVisible();
  await saveShot(page, testInfo, '07-scanner-modal-de.png', { fullPage: false });
  await page.click('#locationScannerModal button:has-text("Abbrechen")');

  // 5. Full German AI scan -> review -> commit success card
  await page.click('#settingsBtn');
  await page.selectOption('#languageSelect', 'de');
  await page.click('#btnSaveSettings');

  await page.setInputFiles('#galleryInput', {
    name: 'drawer.jpg',
    mimeType: 'image/jpeg',
    buffer: TINY_JPEG,
  });
  await expect(page.locator('#photosTray')).toBeVisible();
  await page.click('#btnScan');
  await expect(page.locator('#reviewSection')).toBeVisible();
  await saveShot(page, testInfo, '08-review-items-de.png');

  await page.click('#btnCommit');
  await expect(page.locator('#successCard')).toBeVisible();
  await saveShot(page, testInfo, '09-success-card-de.png');
});
