import test from 'node:test';
import assert from 'node:assert/strict';
import { createRequire } from 'node:module';

const require = createRequire(import.meta.url);
const {
  escapeHtml,
  formatProviderDisplayName,
  formatLanguageLabel,
  extractUUIDFromCode,
  filterLocations,
  computeScanTimeoutMs,
  normalizeTagName,
  findTagByName,
  rememberTag,
  parseTagList,
  mergeTags,
  filterAvailableTags,
} = require('../../../web/static/helpers.js');

test('escapeHtml escapes special HTML characters and handles nullish inputs', () => {
  assert.equal(escapeHtml(null), '');
  assert.equal(escapeHtml(undefined), '');
  assert.equal(escapeHtml(42), '42');
  assert.equal(
    escapeHtml(`<img src="x" onerror='alert("xss")'> & more`),
    '&lt;img src=&quot;x&quot; onerror=&#039;alert(&quot;xss&quot;)&#039;&gt; &amp; more'
  );
});

test('formatProviderDisplayName formats known and custom providers', () => {
  assert.equal(formatProviderDisplayName('gemini'), 'Gemini');
  assert.equal(formatProviderDisplayName('OLLAMA'), 'Ollama');
  assert.equal(formatProviderDisplayName('openai'), 'OpenAI');
  assert.equal(formatProviderDisplayName('anthropic'), 'Claude');
  assert.equal(formatProviderDisplayName('custom'), 'Custom');
  assert.equal(formatProviderDisplayName(''), 'AI');
});

test('formatLanguageLabel includes native name only when distinct', () => {
  assert.equal(formatLanguageLabel({ code: 'en', name: 'English', native_name: 'English' }), 'English');
  assert.equal(formatLanguageLabel({ code: 'de', name: 'German', native_name: 'Deutsch' }), 'German - Deutsch');
  assert.equal(formatLanguageLabel({ code: 'ja', name: 'Japanese', native_name: '日本語' }), 'Japanese - 日本語');
  assert.equal(formatLanguageLabel(null), '');
});

test('extractUUIDFromCode extracts UUIDs from Homebox URLs and raw values', () => {
  const id = 'd3d0bda9-2318-4ca3-850f-de653ad82096';
  assert.equal(extractUUIDFromCode(`https://homebox.homelab/location/${id}`), id);
  assert.equal(extractUUIDFromCode(`https://homebox.homelab/item/${id.toUpperCase()}?tab=items`), id);
  assert.equal(extractUUIDFromCode(id), id);
  assert.equal(extractUUIDFromCode('https://homebox.homelab/a/000-042'), '');
  assert.equal(extractUUIDFromCode('Box 42'), '');
});

test('filterLocations supports tokenized matching and prioritizes exact/prefix matches', () => {
  const locs = [
    { id: '1', name: 'Box 4', displayName: 'Garage / Shelf A / Box 4' },
    { id: '2', name: 'Box 40', displayName: 'Garage / Shelf A / Box 40' },
    { id: '3', name: 'Attic Box 4', displayName: 'Attic / Attic Box 4' },
    { id: '4', name: 'Kitchen', displayName: 'Kitchen' },
  ];

  assert.equal(filterLocations(locs, '').length, 4);
  assert.deepEqual(
    filterLocations(locs, 'garage box 4').map((l) => l.id),
    ['1', '2']
  );
  // Exact name match ("Box 4") ranks ahead of prefix ("Box 40") and substring ("Attic Box 4")
  assert.deepEqual(
    filterLocations(locs, 'box 4').map((l) => l.id),
    ['1', '2', '3']
  );
  assert.deepEqual(filterLocations(locs, 'nonexistent'), []);
});

test('computeScanTimeoutMs scales with AI_TIMEOUT_SECONDS plus 15s buffer', () => {
  assert.equal(computeScanTimeoutMs(60), 75000);
  assert.equal(computeScanTimeoutMs(180), 195000);
  assert.equal(computeScanTimeoutMs(0), 75000);
  assert.equal(computeScanTimeoutMs(undefined), 75000);
  assert.equal(computeScanTimeoutMs('invalid'), 75000);
});

test('findTagByName matches tags case-insensitively and ignores blanks', () => {
  const tags = [
    { id: '1', name: 'Hand Tools' },
    { id: '2', name: 'Audio' },
  ];
  assert.equal(normalizeTagName('  Hand Tools '), 'hand tools');
  assert.deepEqual(findTagByName(tags, 'hand tools'), tags[0]);
  assert.equal(findTagByName(tags, 'XLR'), null);
  assert.equal(findTagByName(tags, '   '), null);
});

test('rememberTag appends unseen tags without duplicating ids', () => {
  const tags = [{ id: '1', name: 'Audio' }];
  assert.deepEqual(rememberTag(tags, { id: '1', name: 'Audio' }), tags);
  assert.deepEqual(rememberTag(tags, { id: '2', name: 'XLR' }), [
    { id: '1', name: 'Audio' },
    { id: '2', name: 'XLR' },
  ]);
  assert.deepEqual(rememberTag(tags, null), tags);
});

test('mergeTags and parseTagList dedupe by id or name', () => {
  assert.deepEqual(parseTagList('not-json'), []);
  assert.deepEqual(
    mergeTags(
      [{ id: '1', name: 'Audio' }],
      [{ id: '1', name: 'Audio' }, { id: '2', name: 'audio' }, { id: '3', name: 'XLR' }]
    ),
    [{ id: '1', name: 'Audio' }, { id: '3', name: 'XLR' }]
  );
});

test('filterAvailableTags hides tags already on the row and supports search', () => {
  const all = [
    { id: '1', name: 'Audio' },
    { id: '2', name: 'XLR' },
    { id: '3', name: 'Hand Tools' },
  ];
  const row = [{ id: '1', name: 'Audio' }];
  assert.deepEqual(filterAvailableTags(all, row, '').map((tag) => tag.id), ['2', '3']);
  assert.deepEqual(filterAvailableTags(all, row, 'xl').map((tag) => tag.id), ['2']);
});
