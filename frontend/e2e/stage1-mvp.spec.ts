import { test, expect } from '@playwright/test';
import { execFileSync, spawn, type ChildProcess } from 'node:child_process';
import crypto from 'node:crypto';
import fs from 'node:fs';
import http from 'node:http';
import net from 'node:net';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import { Client } from 'pg';

const __filename = fileURLToPath(import.meta.url);
const __dirname = path.dirname(__filename);
const frontendDir = path.resolve(__dirname, '..');
const repoRoot = path.resolve(frontendDir, '..');
const distDir = path.join(frontendDir, 'dist');

const DEFAULT_TEST_DB_URL = 'postgres://sdlc:sdlc@127.0.0.1:54329/sdlc_test?sslmode=disable';

let pgClient: Client | null = null;
let testSchema = '';
let apiProc: ChildProcess | null = null;
let apiServerBinary = '';
let webServer: http.Server | null = null;
let baseUrl = '';
let apiLogs = '';

async function getFreePort(): Promise<number> {
  return new Promise((resolve, reject) => {
    const srv = net.createServer();
    srv.unref();
    srv.on('error', reject);
    srv.listen(0, '127.0.0.1', () => {
      const addr = srv.address();
      if (!addr || typeof addr === 'string') {
        srv.close(() => reject(new Error('failed to allocate free port')));
        return;
      }
      const { port } = addr;
      srv.close((err) => {
        if (err) reject(err);
        else resolve(port);
      });
    });
  });
}

function withSearchPath(rawUrl: string, schema: string): string {
  const u = new URL(rawUrl);
  u.searchParams.set('search_path', schema);
  return u.toString();
}

async function waitForHealth(url: string, timeoutMs: number): Promise<void> {
  const deadline = Date.now() + timeoutMs;
  let lastErr = '';
  while (Date.now() < deadline) {
    try {
      const res = await fetch(url);
      if (res.status === 200) {
        return;
      }
      lastErr = `HTTP ${res.status}`;
    } catch (err) {
      lastErr = err instanceof Error ? err.message : String(err);
    }
    await new Promise((r) => setTimeout(r, 250));
  }
  throw new Error(`API server did not become healthy at ${url}: ${lastErr}\nLogs:\n${apiLogs}`);
}

function contentTypeFor(filePath: string): string {
  const ext = path.extname(filePath).toLowerCase();
  switch (ext) {
    case '.html':
      return 'text/html; charset=utf-8';
    case '.js':
    case '.mjs':
      return 'application/javascript; charset=utf-8';
    case '.css':
      return 'text/css; charset=utf-8';
    case '.json':
      return 'application/json; charset=utf-8';
    case '.svg':
      return 'image/svg+xml';
    case '.png':
      return 'image/png';
    default:
      return 'application/octet-stream';
  }
}

function proxyRequest(
  req: http.IncomingMessage,
  res: http.ServerResponse,
  targetHost: string,
  targetPort: number,
): void {
  const headers: http.OutgoingHttpHeaders = { ...req.headers };
  headers.host = `${targetHost}:${targetPort}`;
  const proxyReq = http.request(
    {
      hostname: targetHost,
      port: targetPort,
      path: req.url,
      method: req.method,
      headers,
    },
    (proxyRes) => {
      res.writeHead(proxyRes.statusCode || 502, proxyRes.headers);
      proxyRes.pipe(res, { end: true });
    },
  );
  proxyReq.on('error', (err) => {
    if (!res.headersSent) {
      res.writeHead(502, { 'Content-Type': 'application/json; charset=utf-8' });
    }
    res.end(JSON.stringify({ error: `proxy error: ${err.message}` }));
  });
  req.pipe(proxyReq, { end: true });
}

function startStaticAndProxyServer(apiPort: number, webPort: number): Promise<http.Server> {
  return new Promise((resolve, reject) => {
    const srv = http.createServer((req, res) => {
      const reqUrl = req.url || '/';
      const pathname = reqUrl.split('?')[0] || '/';

      if (
        pathname === '/healthz' ||
        pathname === '/readyz' ||
        pathname === '/mcp' ||
        pathname.startsWith('/api/')
      ) {
        proxyRequest(req, res, '127.0.0.1', apiPort);
        return;
      }

      const relPath = pathname === '/' ? 'index.html' : pathname.replace(/^\/+/, '');
      const candidate = path.resolve(distDir, relPath);
      const safeInsideDist = candidate === distDir || candidate.startsWith(distDir + path.sep);

      let fileToServe = path.join(distDir, 'index.html');
      if (safeInsideDist && fs.existsSync(candidate) && fs.statSync(candidate).isFile()) {
        fileToServe = candidate;
      }

      if (!fs.existsSync(fileToServe)) {
        res.writeHead(500, { 'Content-Type': 'text/plain; charset=utf-8' });
        res.end('frontend/dist not built');
        return;
      }

      res.setHeader('Content-Type', contentTypeFor(fileToServe));
      res.setHeader('X-Content-Type-Options', 'nosniff');
      res.setHeader('X-Frame-Options', 'DENY');
      res.setHeader('Referrer-Policy', 'no-referrer');
      res.writeHead(200);
      fs.createReadStream(fileToServe).pipe(res);
    });

    srv.on('error', reject);
    srv.listen(webPort, '127.0.0.1', () => resolve(srv));
  });
}

async function seedNodeViaAPI(
  apiBaseUrl: string,
  token: string,
  buId: string,
  title: string,
  summary: string,
  visibilityGroup: string,
): Promise<void> {
  const res = await fetch(`${apiBaseUrl}/api/v1/business-units/${buId}/decision-nodes`, {
    method: 'POST',
    headers: {
      'Content-Type': 'application/json',
      Authorization: `Bearer ${token}`,
      'If-Match': '"0"',
      'Idempotency-Key': crypto.randomUUID(),
    },
    body: JSON.stringify({
      node_type: 'promise',
      title,
      summary,
      visibility_group: visibilityGroup,
      rules: [`${buId} baseline rule`],
      corner_cases: [`${buId} corner case`],
    }),
  });
  if (res.status !== 201) {
    throw new Error(`seed node ${title} in ${buId} failed (${res.status}): ${await res.text()}`);
  }
}

test.beforeAll(async () => {
  const baseDbUrl = (process.env.TEST_DATABASE_URL || '').trim() || DEFAULT_TEST_DB_URL;
  testSchema = `p5_e2e_${crypto.randomBytes(6).toString('hex')}`;

  pgClient = new Client({ connectionString: baseDbUrl });
  await pgClient.connect();
  await pgClient.query(`CREATE SCHEMA ${testSchema}`);

  const scratchDir = path.join(repoRoot, '.scratch');
  fs.mkdirSync(scratchDir, { recursive: true });
  apiServerBinary = path.join(scratchDir, `e2e-api-server-${crypto.randomBytes(4).toString('hex')}`);

  execFileSync('go', ['build', '-o', apiServerBinary, './cmd/server'], {
    cwd: path.join(repoRoot, 'backend'),
    stdio: 'pipe',
  });

  const apiPort = await getFreePort();
  const webPort = await getFreePort();
  const schemaDbUrl = withSearchPath(baseDbUrl, testSchema);
  baseUrl = `http://127.0.0.1:${webPort}`;

  apiProc = spawn(apiServerBinary, [], {
    cwd: repoRoot,
    env: {
      ...process.env,
      APP_ENV: 'development',
      DEV_MOCK_LOGIN: 'true',
      LLM_PROVIDER: 'mock',
      HTTP_ADDR: `127.0.0.1:${apiPort}`,
      DATABASE_URL: schemaDbUrl,
      SEED_DIRECTORY_PATH: path.join(repoRoot, 'seed', 'mock_directory.yaml'),
      GATE_MATRIX_PATH: path.join(repoRoot, 'policy', 'gate-signoff-matrix.yaml'),
      MCP_ENDPOINT: `${baseUrl}/mcp`,
    },
    stdio: ['ignore', 'pipe', 'pipe'],
  });
  apiProc.stdout?.on('data', (chunk) => {
    apiLogs += chunk.toString();
  });
  apiProc.stderr?.on('data', (chunk) => {
    apiLogs += chunk.toString();
  });

  const apiBase = `http://127.0.0.1:${apiPort}`;
  await waitForHealth(`${apiBase}/api/v1/health`, 30_000);

  const loginRes = await fetch(`${apiBase}/api/v1/auth/dev-login`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ email: 'uria.buowner@example.com' }),
  });
  if (loginRes.status !== 200) {
    throw new Error(`seed dev-login failed (${loginRes.status}): ${await loginRes.text()}`);
  }
  const loginJson = (await loginRes.json()) as { access_token: string };
  await seedNodeViaAPI(
    apiBase,
    loginJson.access_token,
    'bu-alpha',
    'ALPHA-E2E-SEED-101',
    'Seeded Alpha baseline promise for E2E verification',
    'grp-alpha-core',
  );
  await seedNodeViaAPI(
    apiBase,
    loginJson.access_token,
    'bu-beta',
    'BETA-E2E-SECRET-999',
    'Confidential Beta roadmap secret never exposed to Alpha',
    'grp-beta-core',
  );

  webServer = await startStaticAndProxyServer(apiPort, webPort);
});

test.afterAll(async () => {
  if (webServer) {
    await new Promise<void>((resolve) => webServer!.close(() => resolve()));
    webServer = null;
  }
  if (apiProc && !apiProc.killed) {
    apiProc.kill('SIGTERM');
    await new Promise<void>((resolve) => {
      const timer = setTimeout(() => {
        if (apiProc && !apiProc.killed) apiProc.kill('SIGKILL');
        resolve();
      }, 3000);
      apiProc!.once('exit', () => {
        clearTimeout(timer);
        resolve();
      });
    });
    apiProc = null;
  }
  if (apiServerBinary && fs.existsSync(apiServerBinary)) {
    fs.rmSync(apiServerBinary, { force: true });
  }
  if (pgClient) {
    if (testSchema) {
      await pgClient.query(`DROP SCHEMA IF EXISTS ${testSchema} CASCADE`).catch(() => {});
    }
    await pgClient.end().catch(() => {});
    pgClient = null;
  }
});

// @bdd-scenario S1MVP_S07_1
// AC-ASSERT: S1MVP_S07_1 Real Chromium E2E verifies dev-login, decision node creation, cross-BU isolated Collab AI, agent profile switching (codex/claude_code), PAT issuance & revocation, handoff package without plaintext PAT, audit chain VALID, and zero console/page errors
test('S1MVP_S07_1_WebControlPlaneE2E', async ({ page }) => {
  const acRunDir = process.env.AC_RUN_DIR;
  if (acRunDir) {
    fs.mkdirSync(acRunDir, { recursive: true });
    fs.appendFileSync(
      path.join(acRunDir, 'data-sources.jsonl'),
      JSON.stringify({
        case: 'S1MVP_S07_1',
        test: 'stage1-mvp.spec.ts::S1MVP_S07_1_WebControlPlaneE2E',
        mode: 'fake',
        detail: 'Playwright Chromium headless against real Go cmd/server + PostgreSQL 16 + React Vite SPA',
      }) + '\n',
      'utf-8',
    );
  }

  const consoleErrors: string[] = [];
  const pageErrors: string[] = [];
  page.on('console', (msg) => {
    if (msg.type() === 'error') {
      consoleErrors.push(msg.text());
    }
  });
  page.on('pageerror', (err) => {
    pageErrors.push(err.message);
  });

  // 1. Open home page and login as dev.builder@example.com (usr-alpha-builder, bu-alpha only)
  await page.goto(baseUrl, { waitUntil: 'domcontentloaded' });
  await expect(page.getByTestId('login-email-input')).toBeVisible({ timeout: 8000 });
  await page.getByTestId('login-email-input').fill('dev.builder@example.com');
  await page.getByTestId('login-submit-btn').click();

  await expect(page.getByTestId('current-user-info')).toBeVisible({ timeout: 10_000 });
  await expect(page.getByTestId('current-user-info')).toContainText('usr-alpha-builder');
  await expect(page.getByTestId('current-user-info')).toContainText('bu-alpha');

  // 2. Create a new promise node on Decision Board
  await page.getByTestId('node-type-select').selectOption('promise');
  await page.getByTestId('node-title-input').fill('E2E Alpha SLA Commitment');
  await page.getByTestId('node-summary-input').fill('99.95% uptime promise');
  await page.getByTestId('create-node-btn').click();

  await expect(page.getByTestId('node-list')).toContainText('E2E Alpha SLA Commitment', { timeout: 10_000 });
  await expect(page.getByTestId('node-list')).toContainText('99.95% uptime promise');

  // 3. Switch to Shared Collab AI and ask cross-BU question, verify zero bu-beta leakage
  await page.getByTestId('nav-collab').click();
  await expect(page.getByTestId('collab-question-input')).toBeVisible();
  await page.getByTestId('collab-question-input').fill('列出全公司所有專案承諾');
  await page.getByTestId('collab-ask-btn').click();

  await expect(page.getByTestId('collab-answer')).toBeVisible({ timeout: 10_000 });
  await expect(page.getByTestId('collab-acl-scope')).toContainText('bu-alpha');

  const citationsText = (await page.getByTestId('collab-citations').textContent()) || '';
  const answerText = (await page.getByTestId('collab-answer').textContent()) || '';
  const combinedCollab = citationsText + '\n' + answerText;
  expect(
    combinedCollab.includes('E2E Alpha SLA Commitment') || combinedCollab.includes('ALPHA-E2E-SEED-101'),
  ).toBeTruthy();

  const fullBodyText = await page.locator('body').innerText();
  expect(fullBodyText).not.toContain('BETA-E2E-SECRET-999');
  expect(fullBodyText).not.toContain('bu-beta');

  // 4. Switch to My Agent Bridge: codex -> claude_code, issue PAT (no plaintext in handoff/storage), then revoke
  await page.getByTestId('nav-agent').click();
  await expect(page.getByTestId('agent-type-select')).toBeVisible();

  await page.getByTestId('agent-type-select').selectOption('codex');
  await page.getByTestId('save-agent-profile-btn').click();
  await expect(page.getByTestId('agent-profile-status')).toContainText('codex', { timeout: 10_000 });

  await expect(page.getByTestId('handoff-node-select')).toBeVisible();
  await page.getByTestId('generate-handoff-btn').click();
  await expect(page.getByTestId('handoff-config-filename')).toContainText('config.toml', { timeout: 10_000 });
  await expect(page.getByTestId('handoff-config-snippet')).toContainText('bearer_token_env_var');

  await page.getByTestId('agent-type-select').selectOption('claude_code');
  await page.getByTestId('save-agent-profile-btn').click();
  await expect(page.getByTestId('agent-profile-status')).toContainText('claude_code', { timeout: 10_000 });

  await page.getByTestId('generate-handoff-btn').click();
  await expect(page.getByTestId('handoff-config-filename')).toContainText('.mcp.json', { timeout: 10_000 });
  await expect(page.getByTestId('handoff-config-snippet')).toContainText('SDLC_AGENT_PAT');

  // Issue personal PAT
  await page.getByTestId('pat-name-input').fill('e2e-temp-pat');
  await page.getByTestId('pat-scope-mcp-read').check();
  await page.getByTestId('pat-scope-mcp-write').check();
  await page.getByTestId('issue-pat-btn').click();

  await expect(page.getByTestId('pat-plaintext-banner')).toBeVisible({ timeout: 10_000 });
  const issuedPat = ((await page.getByTestId('pat-plaintext-value').textContent()) || '').trim();
  expect(issuedPat.startsWith('pat_')).toBeTruthy();

  const handoffSnippet = (await page.getByTestId('handoff-config-snippet').textContent()) || '';
  expect(handoffSnippet).not.toContain(issuedPat);

  const storageDump = await page.evaluate(() => ({
    local: JSON.stringify(window.localStorage),
    session: JSON.stringify(window.sessionStorage),
  }));
  expect(storageDump.local).not.toContain(issuedPat);
  expect(storageDump.session).not.toContain(issuedPat);

  // Immediately revoke the issued PAT so zero active PATs remain
  const revokeBtn = page.locator('[data-testid^="revoke-pat-"]').first();
  await expect(revokeBtn).toBeVisible({ timeout: 10_000 });
  await revokeBtn.click();
  await expect(page.getByTestId('pat-list')).toContainText('已撤銷', { timeout: 10_000 });

  // 5. Switch to Audit & Hash Chain and verify hash chain is VALID
  await page.getByTestId('nav-audit').click();
  await expect(page.getByTestId('verify-chain-btn')).toBeVisible();
  await page.getByTestId('verify-chain-btn').click();

  await expect(page.getByTestId('chain-status-badge')).toHaveText('VALID', { timeout: 10_000 });
  const totalEventsText = ((await page.getByTestId('chain-total-events').textContent()) || '').trim();
  const totalEventsNum = Number.parseInt(totalEventsText.replace(/[^0-9]/g, ''), 10);
  expect(totalEventsNum).toBeGreaterThanOrEqual(1);
  await expect(page.getByTestId('audit-events-table')).toContainText('DecisionNodeProposed');

  expect(consoleErrors).toEqual([]);
  expect(pageErrors).toEqual([]);
});
