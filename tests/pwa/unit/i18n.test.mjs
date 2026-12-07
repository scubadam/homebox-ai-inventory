import test from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import path from 'node:path';
import { createRequire } from 'node:module';
import { fileURLToPath } from 'node:url';

const require = createRequire(import.meta.url);
const __dirname = path.dirname(fileURLToPath(import.meta.url));
const {
  stripJsonComments,
  interpolate,
  createTranslator,
  detectPreferredLocale,
} = require('../../../web/static/i18n.js');

test('stripJsonComments strips // comments outside strings while preserving URLs inside strings', () => {
  const input = `// header comment
{
  "url": "https://example.com/a//b", // inline comment
  "msg": "hello"
}`;
  const parsed = JSON.parse(stripJsonComments(input));
  assert.equal(parsed.url, 'https://example.com/a//b');
  assert.equal(parsed.msg, 'hello');
});

test('interpolate replaces placeholders and leaves unknown placeholders intact', () => {
  assert.equal(interpolate('Hello {name}, {count} items', { name: 'Dave', count: 3 }), 'Hello Dave, 3 items');
  assert.equal(interpolate('Count: {count}', { count: 0 }), 'Count: 0');
  assert.equal(interpolate('Keep {missing}', {}), 'Keep {missing}');
});

test('createTranslator falls back to English and then to the raw key', () => {
  const en = { greeting: 'Hello {name}', only_en: 'Fallback text' };
  const de = { greeting: 'Hallo {name}' };
  const t = createTranslator(de, en);
  assert.equal(t('greeting', { name: 'Welt' }), 'Hallo Welt');
  assert.equal(t('only_en'), 'Fallback text');
  assert.equal(t('unknown.key'), 'unknown.key');
});

test('detectPreferredLocale matches exact and region-prefixed browser locales', () => {
  const avail = ['en', 'de', 'fr', 'es'];
  assert.equal(detectPreferredLocale(['de-DE', 'en-US'], avail), 'de');
  assert.equal(detectPreferredLocale(['fr_CA'], avail), 'fr');
  assert.equal(detectPreferredLocale(['ja-JP', 'es-MX'], avail), 'es');
  assert.equal(detectPreferredLocale(['ja-JP'], avail), 'en');
  assert.equal(detectPreferredLocale([], avail), 'en');
});

test('all embedded locale files in web/static/i18n/ parse cleanly and match en.json keys', () => {
  const i18nDir = path.resolve(__dirname, '../../../web/static/i18n');
  const en = JSON.parse(stripJsonComments(fs.readFileSync(path.join(i18nDir, 'en.json'), 'utf8')));
  const enKeys = Object.keys(en).filter((k) => k !== '_meta').sort();

  const files = fs.readdirSync(i18nDir).filter((f) => f.endsWith('.json') || f.endsWith('.jsonc'));
  assert.ok(files.length >= 4, 'expected at least 4 locale files');

  for (const file of files) {
    const doc = JSON.parse(stripJsonComments(fs.readFileSync(path.join(i18nDir, file), 'utf8')));
    assert.ok(doc._meta && doc._meta.code, `${file} missing _meta.code`);
    const keys = Object.keys(doc).filter((k) => k !== '_meta').sort();
    assert.deepEqual(keys, enKeys, `${file} key set does not match en.json`);
  }
});
