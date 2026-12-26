// Self-contained test stack for Playwright E2E tests:
// 1. Starts a mock Homebox REST API + mock Gemini Vision API.
// 2. Builds and runs the real Go cmd/server binary pointed at those mocks.
// Tests can inspect recorded backend calls via GET http://127.0.0.1:17745/__test/state
// and reset state via POST http://127.0.0.1:17745/__test/reset.

import http from 'node:http';
import path from 'node:path';
import fs from 'node:fs';
import { spawn, execFileSync } from 'node:child_process';
import { fileURLToPath } from 'node:url';

const __dirname = path.dirname(fileURLToPath(import.meta.url));
const repoRoot = path.resolve(__dirname, '../..');
const tmpDir = path.join(__dirname, '.tmp');
fs.mkdirSync(tmpDir, { recursive: true });
const binPath = path.join(tmpDir, 'server-test-bin');

const APP_PORT = process.env.PWA_TEST_PORT || '18080';
const MOCK_HB_PORT = Number(process.env.MOCK_HB_PORT || '17745');
const MOCK_AI_PORT = Number(process.env.MOCK_AI_PORT || '17746');

function makeInitialState() {
  return {
    entityTypes: [
      { id: 'type-box', name: 'Box', isLocation: true },
      { id: 'type-loc', name: 'Location', isLocation: true },
      { id: 'type-tools', name: 'Tools', isLocation: false },
      { id: 'type-cables', name: 'Cables', isLocation: false },
      { id: 'type-misc', name: 'Misc', isLocation: false },
    ],
    tree: [
      {
        id: '11111111-1111-4111-8111-111111111111',
        name: 'Garage',
        type: 'location',
        children: [
          {
            id: '22222222-2222-4222-8222-222222222222',
            name: 'Shelf A',
            type: 'location',
            children: [
              {
                id: '33333333-3333-4333-8333-333333333333',
                name: 'Box 4',
                type: 'location',
                children: [],
              },
            ],
          },
        ],
      },
      {
        id: '44444444-4444-4444-8444-444444444444',
        name: 'Office',
        type: 'location',
        children: [],
      },
    ],
    assets: {
      '000-004': [
        {
          id: '33333333-3333-4333-8333-333333333333',
          name: 'Box 4',
          assetId: '000-004',
          entityType: { isLocation: true },
        },
      ],
    },
    createdEntities: [],
    uploadedAttachments: [],
    tags: [],
    lastGeminiPrompt: '',
    nextEntitySeq: 1,
    nextTagSeq: 1,
  };
}

let state = makeInitialState();

function readBody(req) {
  return new Promise((resolve) => {
    const chunks = [];
    req.on('data', (c) => chunks.push(c));
    req.on('end', () => resolve(Buffer.concat(chunks)));
  });
}

function sendJSON(res, status, obj) {
  res.writeHead(status, { 'Content-Type': 'application/json' });
  res.end(JSON.stringify(obj));
}

// 1. Mock Homebox API
const hbServer = http.createServer(async (req, res) => {
  const url = new URL(req.url, `http://127.0.0.1:${MOCK_HB_PORT}`);

  if (url.pathname === '/__test/state' && req.method === 'GET') {
    return sendJSON(res, 200, state);
  }
  if (url.pathname === '/__test/reset' && req.method === 'POST') {
    state = makeInitialState();
    return sendJSON(res, 200, { ok: true });
  }
  if (url.pathname === '/__test/seed-tags' && req.method === 'POST') {
    const body = JSON.parse((await readBody(req)).toString() || '{}');
    const names = Array.isArray(body.names) ? body.names : [];
    state.tags = names.map((name, idx) => ({ id: `tag-seed-${idx + 1}`, name }));
    state.nextTagSeq = state.tags.length + 1;
    return sendJSON(res, 200, { ok: true, tags: state.tags });
  }
  if (url.pathname === '/__test/seed-many-locations' && req.method === 'POST') {
    const children = [];
    for (let i = 1; i <= 700; i++) {
      const hex = i.toString(16).padStart(12, '0');
      children.push({
        id: `aaaaaaaa-aaaa-4aaa-8aaa-${hex}`,
        name: `Bin ${String(i).padStart(3, '0')}`,
        type: 'location',
        children: [],
      });
    }
    // Add an ambiguous duplicate name in another room
    state.tree = [
      {
        id: 'bbbbbbbb-bbbb-4bbb-8bbb-000000000001',
        name: 'Warehouse',
        type: 'location',
        children,
      },
      {
        id: 'bbbbbbbb-bbbb-4bbb-8bbb-000000000002',
        name: 'Attic',
        type: 'location',
        children: [
          {
            id: 'bbbbbbbb-bbbb-4bbb-8bbb-000000000003',
            name: 'Bin 042',
            type: 'location',
            children: [],
          },
        ],
      },
    ];
    return sendJSON(res, 200, { ok: true, count: 703 });
  }
  if (url.pathname === '/api/v1/entity-types' && req.method === 'GET') {
    return sendJSON(res, 200, state.entityTypes);
  }
  if (url.pathname === '/api/v1/entity-types' && req.method === 'POST') {
    const body = JSON.parse((await readBody(req)).toString() || '{}');
    const created = {
      id: `type-custom-${state.entityTypes.length + 1}`,
      name: body.name || 'Custom',
      isLocation: !!body.isLocation,
    };
    state.entityTypes.push(created);
    return sendJSON(res, 201, created);
  }
  if (url.pathname === '/api/v1/tags' && req.method === 'GET') {
    return sendJSON(res, 200, state.tags);
  }
  if (url.pathname === '/api/v1/tags' && req.method === 'POST') {
    const body = JSON.parse((await readBody(req)).toString() || '{}');
    const created = {
      id: `tag-${state.nextTagSeq++}`,
      name: body.name || 'Tag',
    };
    state.tags.push(created);
    return sendJSON(res, 201, created);
  }
  if (url.pathname === '/api/v1/entities/tree' && req.method === 'GET') {
    return sendJSON(res, 200, state.tree);
  }
  if (url.pathname.startsWith('/api/v1/assets/') && req.method === 'GET') {
    const assetId = decodeURIComponent(url.pathname.slice('/api/v1/assets/'.length));
    const items = state.assets[assetId] || [];
    return sendJSON(res, 200, { items });
  }
  if (url.pathname === '/api/v1/entities' && req.method === 'GET') {
    const parentId = url.searchParams.get('parentIds');
    if (parentId === '33333333-3333-4333-8333-333333333333') {
      return sendJSON(res, 200, {
        items: [
          {
            id: 'item-existing-1',
            name: 'HDMI Cable',
            quantity: 2,
            description: '2m braided',
            entityType: { id: 'type-cables', name: 'Cables' },
            tags: [],
          },
        ],
      });
    }
    return sendJSON(res, 200, { items: [] });
  }
  if (url.pathname === '/api/v1/entities' && req.method === 'POST') {
    const body = JSON.parse((await readBody(req)).toString() || '{}');
    const id = `created-${state.nextEntitySeq++}`;
    state.createdEntities.push({ id, ...body });
    return sendJSON(res, 201, { id });
  }
  if (url.pathname.match(/^\/api\/v1\/entities\/[^/]+\/attachments$/) && req.method === 'POST') {
    await readBody(req);
    state.uploadedAttachments.push(url.pathname);
    return sendJSON(res, 201, { id: `att-${state.uploadedAttachments.length}` });
  }
  if (url.pathname.match(/^\/api\/v1\/entities\/[^/]+$/) && req.method === 'GET') {
    return sendJSON(res, 200, { id: url.pathname.split('/').pop(), attachments: [], tags: [] });
  }
  if (url.pathname.match(/^\/api\/v1\/entities\/[^/]+$/) && req.method === 'PUT') {
    await readBody(req);
    return sendJSON(res, 200, { id: url.pathname.split('/').pop() });
  }

  res.writeHead(404);
  res.end('not found');
});

// 2. Mock Gemini API
const aiServer = http.createServer(async (req, res) => {
  const raw = (await readBody(req)).toString();
  try {
    const payload = JSON.parse(raw);
    const promptText = payload?.contents?.[0]?.parts?.[0]?.text || '';
    state.lastGeminiPrompt = promptText;
  } catch {
    state.lastGeminiPrompt = '';
  }

  const isGerman = state.lastGeminiPrompt.includes('OUTPUT LANGUAGE: German');
  const visionResult = isGerman
    ? {
        container_name: 'Werkzeugkiste',
        recommended_new_categories: [],
        recommended_new_tags: [],
        items: [
          {
            name: 'Schraubendreher',
            quantity: 2,
            description: 'Kreuzschlitz PH2',
            category: 'Tools',
            fallback_existing_category: 'Tools',
            tags: [],
            status: 'new',
            existing_id: null,
            photo_indices: [0],
          },
        ],
      }
    : {
        container_name: 'Garage Hardware Bin',
        recommended_new_categories: ['Hand Tools'],
        recommended_new_tags: ['Hand Tools'],
        items: [
          {
            name: 'Phillips Screwdriver',
            quantity: 2,
            description: 'PH2 magnetic tip',
            category: 'Hand Tools',
            fallback_existing_category: 'Tools',
            tags: ['Hand Tools'],
            status: 'new',
            existing_id: null,
            photo_indices: [0],
          },
        ],
      };

  sendJSON(res, 200, {
    candidates: [
      {
        content: {
          parts: [{ text: JSON.stringify(visionResult) }],
        },
      },
    ],
  });
});

await new Promise((resolve) => hbServer.listen(MOCK_HB_PORT, '127.0.0.1', resolve));
await new Promise((resolve) => aiServer.listen(MOCK_AI_PORT, '127.0.0.1', resolve));

// 3. Build & run the real Go server binary
console.log('Building Go server binary for Playwright E2E...');
execFileSync('go', ['build', '-o', binPath, './cmd/server'], {
  cwd: repoRoot,
  stdio: 'inherit',
  env: { ...process.env, GOFLAGS: '-buildvcs=false' },
});

const goProc = spawn(binPath, [], {
  cwd: repoRoot,
  stdio: 'inherit',
  env: {
    ...process.env,
    PORT: APP_PORT,
    HOMEBOX_URL: `http://127.0.0.1:${MOCK_HB_PORT}`,
    HOMEBOX_PUBLIC_URL: `http://127.0.0.1:${MOCK_HB_PORT}`,
    HOMEBOX_API_KEY: 'mock-hb-token',
    AI_PROVIDER: 'gemini',
    AI_MODEL: 'gemini-2.5-flash',
    AI_API_KEY: 'mock-gemini-key',
    AI_BASE_URL: `http://127.0.0.1:${MOCK_AI_PORT}`,
  },
});

function shutdown() {
  goProc.kill('SIGTERM');
  hbServer.close();
  aiServer.close();
  process.exit(0);
}

process.on('SIGINT', shutdown);
process.on('SIGTERM', shutdown);
goProc.on('exit', (code) => {
  hbServer.close();
  aiServer.close();
  process.exit(code ?? 1);
});
