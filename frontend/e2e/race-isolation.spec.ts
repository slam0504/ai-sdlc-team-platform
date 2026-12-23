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
      rules: [`${buId} race baseline rule`],
      corner_cases: [`${buId} race corner case`],
    }),
  });
  if (res.status !== 201) {
    throw new Error(`seed node ${title} in ${buId} failed (${res.status}): ${await res.text()}`);
  }
}

test.beforeAll(async () => {
  const baseDbUrl = (process.env.TEST_DATABASE_URL || '').trim() || DEFAULT_TEST_DB_URL;
  testSchema = `p5_race_${crypto.randomBytes(6).toString('hex')}`;

  pgClient = new Client({ connectionString: baseDbUrl });
  await pgClient.connect();
  await pgClient.query(`CREATE SCHEMA ${testSchema}`);

  const scratchDir = path.join(repoRoot, '.scratch');
  fs.mkdirSync(scratchDir, { recursive: true });
  apiServerBinary = path.join(scratchDir, `race-api-server-${crypto.randomBytes(4).toString('hex')}`);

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
    'ALPHA-RACE-SEED-101',
    'Alpha baseline promise for race isolation regression',
    'grp-alpha-core',
  );
  await seedNodeViaAPI(
    apiBase,
    loginJson.access_token,
    'bu-beta',
    'BETA-RACE-SECRET-777',
    'Confidential Beta roadmap secret that must never overwrite Alpha or another user',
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

test('P5_B5_CrossAccountDelayedResponseRaceDoesNotLeakBetaSecret', async ({ page }) => {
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

  let releaseBetaResponse!: () => void;
  const betaGate = new Promise<void>((resolve) => {
    releaseBetaResponse = resolve;
  });
  let betaInterceptedResolve!: () => void;
  const betaIntercepted = new Promise<void>((resolve) => {
    betaInterceptedResolve = resolve;
  });

  await page.route('**/api/v1/business-units/bu-beta/decision-nodes', async (route) => {
    const response = await route.fetch();
    const body = await response.text();
    betaInterceptedResolve();
    await betaGate;
    await route
      .fulfill({
        status: response.status(),
        headers: response.headers(),
        body,
      })
      .catch(() => {});
  });

  // 1. Login as uria.buowner@example.com (bu-alpha + bu-beta)
  await page.goto(baseUrl, { waitUntil: 'domcontentloaded' });
  await expect(page.getByTestId('login-email-input')).toBeVisible({ timeout: 8000 });
  await page.getByTestId('login-email-input').fill('uria.buowner@example.com');
  await page.getByTestId('login-submit-btn').click();

  await expect(page.getByTestId('current-user-info')).toContainText('usr-uria-owner', { timeout: 10_000 });
  await expect(page.getByTestId('bu-selector')).toHaveValue('bu-alpha', { timeout: 10_000 });
  await expect(page.getByTestId('node-list')).toContainText('ALPHA-RACE-SEED-101', { timeout: 10_000 });

  // 2. Select bu-beta to trigger delayed bu-beta/decision-nodes request, then immediately logout
  await page.getByTestId('bu-selector').selectOption('bu-beta');
  await betaIntercepted;
  await page.getByTestId('logout-btn').click();

  // 3. Login as dev.builder@example.com (bu-alpha only)
  await expect(page.getByTestId('login-email-input')).toBeVisible({ timeout: 8000 });
  await page.getByTestId('login-email-input').fill('dev.builder@example.com');
  await page.getByTestId('login-submit-btn').click();

  await expect(page.getByTestId('current-user-info')).toContainText('usr-alpha-builder', { timeout: 10_000 });
  await expect(page.getByTestId('bu-selector')).toHaveValue('bu-alpha', { timeout: 10_000 });
  await expect(page.getByTestId('node-list')).toContainText('ALPHA-RACE-SEED-101', { timeout: 10_000 });

  // 4. Release the delayed bu-beta response and confirm zero BETA-RACE-SECRET-777 leakage
  releaseBetaResponse();
  await page.waitForTimeout(300);

  await expect(page.getByTestId('current-user-info')).toContainText('usr-alpha-builder');
  await expect(page.getByTestId('node-list')).toContainText('ALPHA-RACE-SEED-101');
  await expect(page.locator('body')).not.toContainText('BETA-RACE-SECRET-777');

  expect(consoleErrors).toEqual([]);
  expect(pageErrors).toEqual([]);
});

test('P5_B5_CrossBUDelayedResponseRaceDoesNotOverwriteSelectedAlpha', async ({ page }) => {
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

  let releaseBetaResponse!: () => void;
  const betaGate = new Promise<void>((resolve) => {
    releaseBetaResponse = resolve;
  });
  let betaInterceptedResolve!: () => void;
  const betaIntercepted = new Promise<void>((resolve) => {
    betaInterceptedResolve = resolve;
  });

  await page.route('**/api/v1/business-units/bu-beta/decision-nodes', async (route) => {
    const response = await route.fetch();
    const body = await response.text();
    betaInterceptedResolve();
    await betaGate;
    await route
      .fulfill({
        status: response.status(),
        headers: response.headers(),
        body,
      })
      .catch(() => {});
  });

  // 1. Login as uria.buowner@example.com
  await page.goto(baseUrl, { waitUntil: 'domcontentloaded' });
  await expect(page.getByTestId('login-email-input')).toBeVisible({ timeout: 8000 });
  await page.getByTestId('login-email-input').fill('uria.buowner@example.com');
  await page.getByTestId('login-submit-btn').click();

  await expect(page.getByTestId('current-user-info')).toContainText('usr-uria-owner', { timeout: 10_000 });
  await expect(page.getByTestId('bu-selector')).toHaveValue('bu-alpha', { timeout: 10_000 });
  await expect(page.getByTestId('node-list')).toContainText('ALPHA-RACE-SEED-101', { timeout: 10_000 });

  // 2. Switch to bu-beta (held), then swiftly switch back to bu-alpha and wait for Alpha nodes
  await page.getByTestId('bu-selector').selectOption('bu-beta');
  await betaIntercepted;
  await page.getByTestId('bu-selector').selectOption('bu-alpha');

  await expect(page.getByTestId('bu-selector')).toHaveValue('bu-alpha');
  await expect(page.getByTestId('node-list')).toContainText('ALPHA-RACE-SEED-101', { timeout: 10_000 });

  // 3. Release the stale bu-beta response and confirm bu-alpha remains intact with zero BETA-RACE-SECRET-777
  releaseBetaResponse();
  await page.waitForTimeout(300);

  await expect(page.getByTestId('bu-selector')).toHaveValue('bu-alpha');
  await expect(page.getByTestId('node-list')).toContainText('ALPHA-RACE-SEED-101');
  await expect(page.locator('body')).not.toContainText('BETA-RACE-SECRET-777');

  expect(consoleErrors).toEqual([]);
  expect(pageErrors).toEqual([]);
});

test('B6: expired session token recovers to interactive login without reload', async ({ page }) => {
  const pageErrors: string[] = [];
  page.on('pageerror', (err) => {
    pageErrors.push(err.message);
  });

  // 1. Open app once, inject expired/invalid JWT into sessionStorage, and reload.
  await page.goto(baseUrl, { waitUntil: 'domcontentloaded' });
  await expect(page.getByTestId('login-email-input')).toBeVisible({ timeout: 8000 });
  await page.evaluate(() => {
    window.sessionStorage.setItem('sdlc_web_session_jwt', 'expired.invalid.jwt');
  });

  const me401Promise = page.waitForResponse(
    (res) => res.url().includes('/api/v1/me') && res.status() === 401,
    { timeout: 10_000 },
  );
  await page.reload({ waitUntil: 'domcontentloaded' });
  await me401Promise;

  // 2. Verify bootstrapping ends and interactive login controls are ready without reload.
  await expect(page.getByText('驗證連線狀態中...')).toHaveCount(0, { timeout: 8000 });
  await expect(page.getByTestId('login-email-input')).toBeVisible({ timeout: 8000 });
  await expect(page.getByTestId('login-email-input')).toBeEnabled();
  await expect(page.getByTestId('login-submit-btn')).toBeVisible();
  await expect(page.getByTestId('login-submit-btn')).toBeEnabled();

  const storedAfter401 = await page.evaluate(() =>
    window.sessionStorage.getItem('sdlc_web_session_jwt'),
  );
  expect(storedAfter401).toBeNull();

  // 3. Log in directly without reloading the page.
  await page.getByTestId('login-email-input').fill('dev.builder@example.com');
  await page.getByTestId('login-submit-btn').click();

  await expect(page.getByTestId('current-user-info')).toContainText('usr-alpha-builder', {
    timeout: 10_000,
  });
  await expect(page.getByTestId('current-user-info')).toContainText('bu-alpha');
  await expect(page.getByTestId('node-list')).toContainText('ALPHA-RACE-SEED-101', {
    timeout: 10_000,
  });

  expect(pageErrors).toEqual([]);
});

test('B7: switching BU during delayed handoff clears busy state and prevents stale handoff leak', async ({
  page,
}) => {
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

  let releaseAlphaHandoff!: () => void;
  const alphaHandoffGate = new Promise<void>((resolve) => {
    releaseAlphaHandoff = resolve;
  });
  let alphaHandoffInterceptedResolve!: () => void;
  const alphaHandoffIntercepted = new Promise<void>((resolve) => {
    alphaHandoffInterceptedResolve = resolve;
  });

  await page.route('**/api/v1/business-units/bu-alpha/decision-nodes/*/handoff*', async (route) => {
    const response = await route.fetch();
    const body = await response.text();
    alphaHandoffInterceptedResolve();
    await alphaHandoffGate;
    await route
      .fulfill({
        status: response.status(),
        headers: response.headers(),
        body,
      })
      .catch(() => {});
  });

  // 1. Login as uria.buowner@example.com (bu-alpha + bu-beta) and open Agent Bridge tab.
  await page.goto(baseUrl, { waitUntil: 'domcontentloaded' });
  await expect(page.getByTestId('login-email-input')).toBeVisible({ timeout: 8000 });
  await page.getByTestId('login-email-input').fill('uria.buowner@example.com');
  await page.getByTestId('login-submit-btn').click();

  await expect(page.getByTestId('current-user-info')).toContainText('usr-uria-owner', {
    timeout: 10_000,
  });
  await expect(page.getByTestId('bu-selector')).toHaveValue('bu-alpha', { timeout: 10_000 });
  await expect(page.getByTestId('node-list')).toContainText('ALPHA-RACE-SEED-101', {
    timeout: 10_000,
  });

  await page.getByTestId('nav-agent').click();
  await expect(page.getByTestId('generate-handoff-btn')).toBeEnabled({ timeout: 8000 });

  // 2. Trigger delayed bu-alpha handoff, then switch to bu-beta before it resolves.
  await page.getByTestId('generate-handoff-btn').click();
  await alphaHandoffIntercepted;

  await page.getByTestId('bu-selector').selectOption('bu-beta');
  await expect(page.getByTestId('bu-selector')).toHaveValue('bu-beta');

  // 3. All independent action buttons must remain enabled (no stuck busy state).
  await expect(page.getByTestId('save-agent-profile-btn')).toBeEnabled();
  await expect(page.getByTestId('issue-pat-btn')).toBeEnabled();
  await expect(page.getByTestId('generate-handoff-btn')).toBeEnabled({ timeout: 10_000 });

  // 4. Release delayed bu-alpha handoff and verify no stale bu-alpha handoff leaks onto bu-beta view.
  releaseAlphaHandoff();
  await page.waitForTimeout(300);

  await expect(page.getByTestId('handoff-work-brief')).toHaveCount(0);
  await expect(page.locator('body')).not.toContainText('ALPHA-RACE-SEED-101');

  // 5. Generate bu-beta handoff and issue + immediately revoke a test PAT cleanly.
  await page.getByTestId('generate-handoff-btn').click();
  await expect(page.getByTestId('handoff-work-brief')).toBeVisible({ timeout: 10_000 });
  await expect(page.getByTestId('handoff-work-brief')).toContainText('BETA-RACE-SECRET-777');
  await expect(page.getByTestId('handoff-work-brief')).toContainText('bu-beta');

  await page.getByTestId('pat-name-input').fill('b7-regression-temp-pat');
  await page.getByTestId('issue-pat-btn').click();
  await expect(page.getByTestId('pat-plaintext-banner')).toBeVisible({ timeout: 10_000 });
  await page.getByTestId('pat-plaintext-close-btn').click();

  const revokeBtn = page.locator('[data-testid^="revoke-pat-"]').first();
  await expect(revokeBtn).toBeEnabled({ timeout: 8000 });
  await revokeBtn.click();

  await expect(page.getByTestId('pat-list')).toContainText('已撤銷', { timeout: 10_000 });
  await expect(page.locator('[data-testid^="revoke-pat-"]')).toHaveCount(0);

  expect(consoleErrors).toEqual([]);
  expect(pageErrors).toEqual([]);
});

test('B8: Agent profile load failure blocks save and token 500 preserves custom_config', async ({
  page,
}) => {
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

  // Seed existing agent profile for dev.builder@example.com via real API
  const loginRes = await fetch(`${baseUrl}/api/v1/auth/dev-login`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ email: 'dev.builder@example.com' }),
  });
  expect(loginRes.status).toBe(200);
  const { access_token: builderToken } = (await loginRes.json()) as { access_token: string };

  const seedProfileRes = await fetch(`${baseUrl}/api/v1/me/agent-profile`, {
    method: 'PUT',
    headers: {
      'Content-Type': 'application/json',
      Authorization: `Bearer ${builderToken}`,
    },
    body: JSON.stringify({
      agent_type: 'codex',
      workspace_path_template: '~/custom-ws/{bu_id}',
      output_format: 'markdown',
      enabled_tools: ['promise.read', 'goal.get_snapshot'],
      custom_config: { editor_theme: 'nord' },
    }),
  });
  expect(seedProfileRes.status).toBe(200);

  // Login via UI as dev.builder@example.com
  await page.goto(baseUrl, { waitUntil: 'domcontentloaded' });
  await expect(page.getByTestId('login-email-input')).toBeVisible({ timeout: 8000 });
  await page.getByTestId('login-email-input').fill('dev.builder@example.com');
  await page.getByTestId('login-submit-btn').click();
  await expect(page.getByTestId('current-user-info')).toContainText('usr-alpha-builder', {
    timeout: 10_000,
  });

  // Scenario A: GET /api/v1/me/agent-profile returns 500
  await page.route('**/api/v1/me/agent-profile', async (route) => {
    if (route.request().method() === 'GET') {
      await route.fulfill({
        status: 500,
        contentType: 'application/problem+json',
        body: JSON.stringify({
          status: 500,
          title: 'Internal Server Error',
          detail: 'simulated profile fetch outage',
        }),
      });
      return;
    }
    await route.continue();
  });

  await page.getByTestId('nav-agent').click();
  await expect(page.getByTestId('retry-agent-profile-btn')).toBeVisible({ timeout: 8000 });
  await expect(page.getByTestId('save-agent-profile-btn')).toBeDisabled();
  await expect(page.getByTestId('agent-profile-error')).toBeVisible();

  // Remove 500 intercept and click retry
  await page.unroute('**/api/v1/me/agent-profile');
  await page.getByTestId('retry-agent-profile-btn').click();

  await expect(page.getByTestId('agent-type-select')).toHaveValue('codex', { timeout: 8000 });
  await expect(page.getByTestId('agent-workspace-input')).toHaveValue('~/custom-ws/{bu_id}');
  await expect(page.getByTestId('save-agent-profile-btn')).toBeEnabled();

  const afterARes = await fetch(`${baseUrl}/api/v1/me/agent-profile`, {
    headers: { Authorization: `Bearer ${builderToken}` },
  });
  expect(afterARes.status).toBe(200);
  const afterAProfile = (await afterARes.json()) as {
    agent_type: string;
    custom_config?: Record<string, string>;
  };
  expect(afterAProfile.agent_type).toBe('codex');
  expect(afterAProfile.custom_config?.editor_theme).toBe('nord');

  // Scenario B: GET /api/v1/me/tokens returns 500 while agent profile succeeds
  await page.getByTestId('nav-board').click();
  await page.route('**/api/v1/me/tokens', async (route) => {
    if (route.request().method() === 'GET') {
      await route.fulfill({
        status: 500,
        contentType: 'application/problem+json',
        body: JSON.stringify({
          status: 500,
          title: 'Internal Server Error',
          detail: 'simulated token list outage',
        }),
      });
      return;
    }
    await route.continue();
  });

  await page.getByTestId('nav-agent').click();
  await expect(page.getByTestId('retry-agent-tokens-btn')).toBeVisible({ timeout: 8000 });
  await expect(page.getByTestId('agent-tokens-error')).toBeVisible();
  await expect(page.getByTestId('agent-type-select')).toHaveValue('codex', { timeout: 8000 });
  await expect(page.getByTestId('agent-workspace-input')).toHaveValue('~/custom-ws/{bu_id}');
  await expect(page.getByTestId('save-agent-profile-btn')).toBeEnabled();

  await page.getByTestId('agent-type-select').selectOption('gemini_cli');
  await page.getByTestId('save-agent-profile-btn').click();
  await expect(page.getByTestId('agent-profile-status')).toContainText('gemini_cli', {
    timeout: 10_000,
  });

  const afterBRes = await fetch(`${baseUrl}/api/v1/me/agent-profile`, {
    headers: { Authorization: `Bearer ${builderToken}` },
  });
  expect(afterBRes.status).toBe(200);
  const afterBProfile = (await afterBRes.json()) as {
    agent_type: string;
    workspace_path_template: string;
    custom_config?: Record<string, string>;
  };
  expect(afterBProfile.agent_type).toBe('gemini_cli');
  expect(afterBProfile.workspace_path_template).toBe('~/custom-ws/{bu_id}');
  expect(afterBProfile.custom_config?.editor_theme).toBe('nord');

  // Verify token retry works once 500 clears
  await page.unroute('**/api/v1/me/tokens');
  await page.getByTestId('retry-agent-tokens-btn').click();
  await expect(page.getByTestId('retry-agent-tokens-btn')).toHaveCount(0, { timeout: 8000 });

  // S5: Unchecking all MCP tools shows warning and disables save
  const toolCheckboxes = page.locator('.checkbox-grid input[type="checkbox"]');
  const checkboxCount = await toolCheckboxes.count();
  for (let i = 0; i < checkboxCount; i += 1) {
    const box = toolCheckboxes.nth(i);
    if (await box.isChecked()) {
      await box.uncheck();
    }
  }
  await expect(page.getByTestId('agent-tools-empty-warning')).toBeVisible();
  await expect(page.getByTestId('save-agent-profile-btn')).toBeDisabled();

  await toolCheckboxes.first().check();
  await expect(page.getByTestId('agent-tools-empty-warning')).toHaveCount(0);
  await expect(page.getByTestId('save-agent-profile-btn')).toBeEnabled();

  expect(pageErrors).toEqual([]);
  expect(consoleErrors.filter((msg) => !msg.includes('500'))).toEqual([]);
});

test('B9: delayed initial PAT list response does not overwrite newly issued PAT', async ({
  page,
}) => {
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

  // 1. Login as dev.builder@example.com
  await page.goto(baseUrl, { waitUntil: 'domcontentloaded' });
  await expect(page.getByTestId('login-email-input')).toBeVisible({ timeout: 8000 });
  await page.getByTestId('login-email-input').fill('dev.builder@example.com');
  await page.getByTestId('login-submit-btn').click();
  await expect(page.getByTestId('current-user-info')).toContainText('usr-alpha-builder', {
    timeout: 10_000,
  });

  // 2. Intercept first GET /api/v1/me/tokens (hold empty list response), let 2nd+ pass through
  let interceptedFirstGet = false;
  let releaseFirstGet!: () => void;
  const firstGetGate = new Promise<void>((resolve) => {
    releaseFirstGet = resolve;
  });
  let firstGetSeenResolve!: () => void;
  const firstGetSeen = new Promise<void>((resolve) => {
    firstGetSeenResolve = resolve;
  });

  await page.route('**/api/v1/me/tokens', async (route) => {
    if (route.request().method() === 'GET' && !interceptedFirstGet) {
      interceptedFirstGet = true;
      firstGetSeenResolve();
      await firstGetGate;
      await route
        .fulfill({
          status: 200,
          contentType: 'application/json',
          body: JSON.stringify({ items: [] }),
        })
        .catch(() => {});
      return;
    }
    await route.continue();
  });

  // 3. Navigate to Agent Bridge tab and issue PAT while initial GET is still delayed
  await page.getByTestId('nav-agent').click();
  await firstGetSeen;

  await page.getByTestId('pat-name-input').fill('race-b9-token');
  await page.getByTestId('issue-pat-btn').click();

  await expect(page.getByTestId('pat-plaintext-banner')).toBeVisible({ timeout: 10_000 });
  await expect(page.getByTestId('pat-plaintext-value')).toContainText('pat_');
  await expect(page.getByTestId('pat-list')).toContainText('race-b9-token', { timeout: 10_000 });

  const revokeBtn = page.locator('[data-testid^="revoke-pat-"]').first();
  await expect(revokeBtn).toBeVisible();
  await expect(revokeBtn).toBeEnabled();

  // 4. Release delayed initial empty GET /api/v1/me/tokens response and confirm new PAT stays
  releaseFirstGet();
  await page.waitForTimeout(300);

  await expect(page.getByTestId('pat-list')).toContainText('race-b9-token');
  await expect(page.getByTestId('pat-list')).not.toContainText('尚未核發任何個人權杖');
  await expect(revokeBtn).toBeVisible();
  await expect(revokeBtn).toBeEnabled();

  // 5. Revoke via UI and verify against real backend API that revoked_at is non-empty
  await revokeBtn.click();
  await expect(page.getByTestId('pat-list')).toContainText('已撤銷', { timeout: 10_000 });
  await expect(page.locator('[data-testid^="revoke-pat-"]')).toHaveCount(0);

  const loginRes = await fetch(`${baseUrl}/api/v1/auth/dev-login`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ email: 'dev.builder@example.com' }),
  });
  expect(loginRes.status).toBe(200);
  const { access_token: builderToken } = (await loginRes.json()) as { access_token: string };

  const tokensRes = await fetch(`${baseUrl}/api/v1/me/tokens`, {
    headers: { Authorization: `Bearer ${builderToken}` },
  });
  expect(tokensRes.status).toBe(200);
  const tokensBody = (await tokensRes.json()) as {
    items: Array<{ token_id: string; name: string; revoked_at?: string | null }>;
  };
  const b9Tokens = tokensBody.items.filter((t) => t.name === 'race-b9-token');
  expect(b9Tokens.length).toBeGreaterThanOrEqual(1);
  for (const tok of b9Tokens) {
    expect(tok.revoked_at).toBeTruthy();
  }
  expect(tokensBody.items.filter((t) => !t.revoked_at)).toHaveLength(0);

  expect(consoleErrors).toEqual([]);
  expect(pageErrors).toEqual([]);
});
