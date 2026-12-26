import { test, expect } from '@playwright/test';

const MOCK_HB_URL = `http://127.0.0.1:${process.env.MOCK_HB_PORT || '17745'}`;

// Minimal valid 1x1 JPEG buffer for file upload tests
const TINY_JPEG = Buffer.from(
  '/9j/4AAQSkZJRgABAQAAAQABAAD/2wBDAAMCAgMCAgMDAwMEAwMEBQgFBQQEBQoHBwYIDAoMDAsKCwsNDhIQDQ4RDgsLEBYQERMUFRUVDA8XGBYUGBIUFRT/wAALCAABAAEBAREA/8QAFAABAAAAAAAAAAAAAAAAAAAACf/EABQQAQAAAAAAAAAAAAAAAAAAAAD/2gAIAQEAAD8AKp//2Q==',
  'base64'
);

async function resetMockBackend(request) {
  const res = await request.post(`${MOCK_HB_URL}/__test/reset`);
  expect(res.ok()).toBeTruthy();
}

async function getMockState(request) {
  const res = await request.get(`${MOCK_HB_URL}/__test/state`);
  expect(res.ok()).toBeTruthy();
  return res.json();
}

test.beforeEach(async ({ page, request }) => {
  await resetMockBackend(request);
  // Avoid external CDN flake in offline/air-gapped CI while preserving Tailwind's .hidden utility
  await page.route('https://cdn.tailwindcss.com/**', (route) =>
    route.fulfill({
      status: 200,
      contentType: 'application/javascript',
      body: 'window.tailwind = {}; document.head.appendChild(Object.assign(document.createElement("style"), { textContent: ".hidden{display:none!important;}" }));',
    })
  );
});

test('bootstraps cleanly with zero console/page errors and switches modes', async ({ page }) => {
  const errors = [];
  page.on('pageerror', (err) => errors.push(err.message));
  page.on('console', (msg) => {
    if (msg.type() === 'error') errors.push(msg.text());
  });

  await page.goto('/');
  // Parent location searchable combobox loads all 4 locations when opened
  await page.click('#parentLocationSearch');
  await expect(page.locator('#parentLocationDropdown button[data-loc-id]')).toHaveCount(5); // empty + 4 locations
  await expect(page.locator('#containerType option')).toHaveCount(2);

  // Switch to Re-Inventory mode
  await page.click('#modeUpdateBtn');
  await expect(page.locator('#updateContainerFields')).toBeVisible();
  await expect(page.locator('#newContainerFields')).toBeHidden();

  // Search and select Box 4 via the combobox, then verify existing items preview loads
  await page.fill('#existingContainerSearch', 'garage box 4');
  await page.click('#existingContainerDropdown button[data-loc-id="33333333-3333-4333-8333-333333333333"]');
  await expect(page.locator('#existingContainerSelect')).toHaveValue('33333333-3333-4333-8333-333333333333');
  await expect(page.locator('#existingItemsPreview')).toContainText('1');

  // Switch to Add Items mode
  await page.click('#modeAddBtn');
  await expect(page.locator('#updateContainerFields')).toBeVisible();

  expect(errors).toEqual([]);
});

test('700-location searchable combobox filters smoothly, caps DOM rows, and supports keyboard nav', async ({
  page,
  request,
}) => {
  const seedRes = await request.post(`${MOCK_HB_URL}/__test/seed-many-locations`);
  expect(seedRes.ok()).toBeTruthy();

  await page.goto('/');
  await page.click('#parentLocationSearch');

  // Renders at most 50 matches + the "Showing 50 of N" footer
  await expect(page.locator('#parentLocationDropdown button[data-idx]')).toHaveCount(50);
  await expect(page.locator('#parentLocationDropdown')).toContainText('Showing 50 of 703 locations');

  // Tokenized search narrows 703 locations to 1 exact match
  await page.fill('#parentLocationSearch', 'warehouse bin 512');
  await expect(page.locator('#parentLocationDropdown button[data-idx]')).toHaveCount(1);

  // Keyboard ArrowDown + Enter selects the highlighted location
  await page.keyboard.press('ArrowDown');
  await page.keyboard.press('Enter');
  await expect(page.locator('#parentLocation')).toHaveValue('aaaaaaaa-aaaa-4aaa-8aaa-000000000200');
  await expect(page.locator('#parentLocationSearch')).toHaveValue('Warehouse / Bin 512');

  // Clear button resets selection
  await page.click('#parentLocationClear');
  await expect(page.locator('#parentLocation')).toHaveValue('');
  await expect(page.locator('#parentLocationSearch')).toHaveValue('');
});

test('QR and barcode lookup auto-selects UUID, Asset ID, and exact matches, and handles ambiguity', async ({
  page,
  request,
}) => {
  await page.goto('/');
  await page.click('#modeUpdateBtn');

  // 1. Homebox /location/<uuid> QR URL (simulated via keyboard/HID barcode scanner Enter)
  await page.fill(
    '#existingContainerSearch',
    'https://homebox.homelab/location/44444444-4444-4444-8444-444444444444'
  );
  await page.keyboard.press('Enter');
  await expect(page.locator('#existingContainerSelect')).toHaveValue('44444444-4444-4444-8444-444444444444');
  await expect(page.locator('#existingContainerStatus')).toContainText('Selected: Office');

  // 2. Homebox /a/<assetId> QR URL resolved via GET /api/locations/lookup
  await page.fill('#existingContainerSearch', 'https://homebox.homelab/a/000-004');
  await page.keyboard.press('Enter');
  await expect(page.locator('#existingContainerSelect')).toHaveValue('33333333-3333-4333-8333-333333333333');
  await expect(page.locator('#existingContainerStatus')).toContainText('Selected via Asset ID: Garage / Shelf A / Box 4');
  await expect(page.locator('#existingItemsPreview')).toContainText('1');

  // 3. Raw asset ID barcode (000-004) on parent location picker
  await page.click('#modeNewBtn');
  await page.fill('#parentLocationSearch', '000-004');
  await page.keyboard.press('Enter');
  await expect(page.locator('#parentLocation')).toHaveValue('33333333-3333-4333-8333-333333333333');

  // 4. Ambiguous scan (two "Bin 042" containers) prefills search and opens dropdown instead of guessing
  await request.post(`${MOCK_HB_URL}/__test/seed-many-locations`);
  await page.reload();
  await page.fill('#parentLocationSearch', 'Bin 042');
  await page.keyboard.press('Enter');
  await expect(page.locator('#parentLocation')).toHaveValue('');
  await expect(page.locator('#parentLocationDropdown')).toBeVisible();
  await expect(page.locator('#parentLocationDropdown button[data-idx]')).toHaveCount(2);
  await expect(page.locator('#parentLocationStatus')).toContainText('2 locations match');

  // 5. Camera scanner modal opens and closes cleanly (mocking Html5Qrcode to simulate a real scan callback)
  await page.evaluate(() => {
    window.Html5Qrcode = class MockHtml5Qrcode {
      async start(_cam, _cfg, onSuccess) {
        this.isScanning = true;
        setTimeout(() => onSuccess('https://homebox.homelab/location/bbbbbbbb-bbbb-4bbb-8bbb-000000000003'), 50);
      }
      async stop() { this.isScanning = false; }
      async clear() {}
    };
  });
  await page.click('button[aria-label="Scan parent location QR or barcode"]');
  await expect(page.locator('#locationScannerModal')).toBeHidden();
  await expect(page.locator('#parentLocation')).toHaveValue('bbbbbbbb-bbbb-4bbb-8bbb-000000000003');
  await expect(page.locator('#parentLocationSearch')).toHaveValue('Attic / Bin 042');
});

test('Settings modal saves AI language to localStorage and persists across reload', async ({ page }) => {
  await page.goto('/');
  await page.click('#settingsBtn');
  await expect(page.locator('#settingsModal')).toBeVisible();

  // Built-in language list loaded from /api/bootstrap
  await expect(page.locator('#languageSelect option[value="de"]')).toHaveCount(1);
  await page.selectOption('#languageSelect', 'de');
  await page.click('#settingsModal button:has-text("Save")');
  await expect(page.locator('#settingsModal')).toBeHidden();

  // Reload and verify persisted selection
  await page.reload();
  await page.click('#settingsBtn');
  await expect(page.locator('#languageSelect')).toHaveValue('de');

  // Custom free-text language
  await page.selectOption('#languageSelect', '__custom__');
  await expect(page.locator('#languageCustom')).toBeVisible();
  await page.fill('#languageCustom', 'Swiss German');
  await page.click('#settingsModal button:has-text("Save")');

  await page.reload();
  await page.click('#settingsBtn');
  await expect(page.locator('#languageSelect')).toHaveValue('__custom__');
  await expect(page.locator('#languageCustom')).toHaveValue('Swiss German');
});

test('UI language selector translates interface, shows unverified notice, and persists across reload', async ({
  page,
}) => {
  await page.goto('/');
  await expect(page.locator('#modeNewBtn')).toContainText('New Box');

  // Switch UI language to German
  await page.click('#settingsBtn');
  await expect(page.locator('#uiLanguageSelect option[value="de"]')).toHaveCount(1);
  await page.selectOption('#uiLanguageSelect', 'de');
  await expect(page.locator('#uiLanguageNotice')).toBeVisible();
  await page.click('#btnSaveSettings');
  await expect(page.locator('#settingsModal')).toBeHidden();

  // Verify DOM translated and html[lang] updated
  await expect(page.locator('html')).toHaveAttribute('lang', 'de');
  await expect(page.locator('#modeNewBtn')).toContainText('Neue Box');
  await expect(page.locator('#modeUpdateBtn')).toContainText('Neu erfassen');
  await expect(page.locator('#step1Title')).toContainText('Ziel & Behälter');

  // Reload and verify German persists from localStorage
  await page.reload();
  await expect(page.locator('html')).toHaveAttribute('lang', 'de');
  await expect(page.locator('#modeNewBtn')).toContainText('Neue Box');

  // Switch back to English and verify unverified notice hides
  await page.click('#settingsBtn');
  await page.selectOption('#uiLanguageSelect', 'en');
  await expect(page.locator('#uiLanguageNotice')).toBeHidden();
  await page.click('#btnSaveSettings');
  await expect(page.locator('html')).toHaveAttribute('lang', 'en');
  await expect(page.locator('#modeNewBtn')).toContainText('New Box');
});

test('Quick Category Creation modal creates a new Homebox entity type', async ({ page, request }) => {
  await page.goto('/');
  await page.click('header button:has-text("+ Type")');
  await expect(page.locator('#newCategoryModal')).toBeVisible();

  await page.fill('#modalCategoryName', 'Fasteners');
  await page.click('#newCategoryModal button:has-text("Create")');
  await expect(page.locator('#newCategoryModal')).toBeHidden();

  const state = await getMockState(request);
  expect(state.entityTypes.some((t) => t.name === 'Fasteners')).toBeTruthy();
});

test('Suggested category can be added as a tag and saved on the item', async ({ page, request }) => {
  await page.goto('/');

  await page.setInputFiles('#galleryInput', {
    name: 'drawer.jpg',
    mimeType: 'image/jpeg',
    buffer: TINY_JPEG,
  });
  await expect(page.locator('#photosTray')).toBeVisible();

  await page.click('#btnScan');
  await expect(page.locator('#recommendedCategoriesBanner')).toBeVisible();
  await expect(page.locator('#recCatsList')).toContainText('Hand Tools');
  await expect(page.locator('#recommendedTagsBanner')).toBeVisible();
  await expect(page.locator('#recTagsList')).toContainText('Hand Tools');

  await page.click('#recTagsList button:has-text("Add tag")');
  await expect(page.locator('#recTagsList')).toContainText('Tagged items "Hand Tools"');
  await expect(page.locator('#itemsList .item-tags')).toContainText('Hand Tools');

  await page.click('#btnCommit');
  await expect(page.locator('#successCard')).toBeVisible();

  const afterCommit = await getMockState(request);
  const taggedItem = afterCommit.createdEntities.find((e) => e.name === 'Phillips Screwdriver');
  expect(taggedItem).toBeTruthy();
  expect(afterCommit.tags.some((tag) => tag.name === 'Hand Tools')).toBeTruthy();
  expect(taggedItem.tagIds).toEqual([afterCommit.tags.find((tag) => tag.name === 'Hand Tools').id]);
});

test('Existing Homebox tags auto-apply on scan and skip the new-tag banner', async ({ page, request }) => {
  const seedRes = await request.post(`${MOCK_HB_URL}/__test/seed-tags`, {
    data: { names: ['Hand Tools'] },
  });
  expect(seedRes.ok()).toBeTruthy();

  await page.goto('/');
  await page.setInputFiles('#galleryInput', {
    name: 'drawer.jpg',
    mimeType: 'image/jpeg',
    buffer: TINY_JPEG,
  });
  await page.click('#btnScan');
  await expect(page.locator('#itemsList .item-tags')).toContainText('Hand Tools');
  await expect(page.locator('#recommendedTagsBanner')).toBeHidden();

  await page.click('#btnCommit');
  await expect(page.locator('#successCard')).toBeVisible();

  const afterCommit = await getMockState(request);
  const taggedItem = afterCommit.createdEntities.find((e) => e.name === 'Phillips Screwdriver');
  expect(taggedItem.tagIds).toEqual(['tag-seed-1']);
});

test('Per-item tag picker can create a custom tag and save it', async ({ page, request }) => {
  await page.goto('/');
  await page.setInputFiles('#galleryInput', {
    name: 'drawer.jpg',
    mimeType: 'image/jpeg',
    buffer: TINY_JPEG,
  });
  await page.click('#btnScan');
  await expect(page.locator('#itemsList .item-add-tag')).toBeVisible();

  await page.click('#itemsList .item-add-tag');
  await expect(page.locator('#itemsList .item-tag-input')).toBeVisible();
  await page.fill('#itemsList .item-tag-input', 'Drawer');
  await page.click('#itemsList .item-tag-picker button:has-text("Create tag")');
  await expect(page.locator('#itemsList .item-tags')).toContainText('Drawer');

  await page.click('#btnCommit');
  await expect(page.locator('#successCard')).toBeVisible();

  const afterCommit = await getMockState(request);
  const taggedItem = afterCommit.createdEntities.find((e) => e.name === 'Phillips Screwdriver');
  expect(afterCommit.tags.some((tag) => tag.name === 'Drawer')).toBeTruthy();
  expect(taggedItem.tagIds).toContain(afterCommit.tags.find((tag) => tag.name === 'Drawer').id);
});

test('Full flow: upload photo, scan with German AI language, review, and commit to Homebox', async ({
  page,
  request,
}) => {
  await page.goto('/');

  // Pick German in Settings
  await page.click('#settingsBtn');
  await page.selectOption('#languageSelect', 'de');
  await page.click('#settingsModal button:has-text("Save")');

  // Upload a JPEG via the hidden gallery input
  await page.setInputFiles('#galleryInput', {
    name: 'drawer.jpg',
    mimeType: 'image/jpeg',
    buffer: TINY_JPEG,
  });

  await expect(page.locator('#photosTray')).toBeVisible();
  await expect(page.locator('#photoCount')).toHaveText('1');

  // Trigger AI Scan
  await page.click('#btnScan');
  await expect(page.locator('#itemsList')).toBeVisible();
  await expect(page.locator('#containerName')).toHaveValue('Werkzeugkiste');
  await expect(page.locator('#itemsList .item-name').first()).toHaveValue('Schraubendreher');

  // Verify backend received the German language instruction
  const afterScan = await getMockState(request);
  expect(afterScan.lastGeminiPrompt).toContain('OUTPUT LANGUAGE: German (Deutsch)');

  // Commit to Homebox
  await page.click('#btnCommit');
  await expect(page.locator('#successCard')).toBeVisible();

  const afterCommit = await getMockState(request);
  expect(afterCommit.createdEntities.length).toBeGreaterThanOrEqual(2); // container + 1 item
  expect(afterCommit.createdEntities.some((e) => e.name === 'Werkzeugkiste')).toBeTruthy();
  expect(afterCommit.createdEntities.some((e) => e.name === 'Schraubendreher')).toBeTruthy();
});
