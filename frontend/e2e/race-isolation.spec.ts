import { test, expect, type Page } from '@playwright/test';
import { startTestEnvironment, type TestEnvironment } from './helpers/test-server';

async function openGovernancePanel(page: Page, expectedUserId: string) {
  await expect(page.getByTestId('s2-workspace-shell')).toBeVisible({ timeout: 10_000 });
  const toggle = page.getByTestId('s2-nav-governance-toggle');
  await expect(toggle).toBeVisible({ timeout: 10_000 });
  if ((await toggle.getAttribute('aria-expanded')) !== 'true') {
    await toggle.click();
  }
  await expect(page.getByTestId('current-user-info')).toContainText(expectedUserId, {
    timeout: 10_000,
  });
}

async function openStage1Board(page: Page, expectedUserId: string) {
  await openGovernancePanel(page, expectedUserId);
  await page.getByTestId('nav-board').click();
}

let env: TestEnvironment | null = null;
let baseUrl = '';

test.beforeAll(async () => {
  env = await startTestEnvironment({
    schemaPrefix: 'p5_race',
    binaryPrefix: 'race-api-server',
    seeds: [
      {
        buId: 'bu-alpha',
        title: 'ALPHA-RACE-SEED-101',
        summary: 'Alpha baseline promise for race isolation regression',
        visibilityGroup: 'grp-alpha-core',
        rules: ['bu-alpha race baseline rule'],
        cornerCases: ['bu-alpha race corner case'],
      },
      {
        buId: 'bu-beta',
        title: 'BETA-RACE-SECRET-777',
        summary: 'Confidential Beta roadmap secret that must never overwrite Alpha or another user',
        visibilityGroup: 'grp-beta-core',
        rules: ['bu-beta race baseline rule'],
        cornerCases: ['bu-beta race corner case'],
      },
    ],
  });
  baseUrl = env.baseUrl;
});

test.afterAll(async () => {
  if (env) {
    await env.stop();
    env = null;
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

  await openStage1Board(page, 'usr-uria-owner');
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

  await openStage1Board(page, 'usr-alpha-builder');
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

  await openStage1Board(page, 'usr-uria-owner');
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

  await openStage1Board(page, 'usr-alpha-builder');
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

  await openStage1Board(page, 'usr-uria-owner');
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
  await openGovernancePanel(page, 'usr-alpha-builder');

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
  await openGovernancePanel(page, 'usr-alpha-builder');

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

test('R2: create node clears form immediately after POST and preserves draft during delayed refresh', async ({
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

  // 1. Login as dev.builder@example.com and wait for initial bu-alpha list load.
  await page.goto(baseUrl, { waitUntil: 'domcontentloaded' });
  await expect(page.getByTestId('login-email-input')).toBeVisible({ timeout: 8000 });
  await page.getByTestId('login-email-input').fill('dev.builder@example.com');
  await page.getByTestId('login-submit-btn').click();
  await openStage1Board(page, 'usr-alpha-builder');
  await expect(page.getByTestId('node-list')).toContainText('ALPHA-RACE-SEED-101', {
    timeout: 10_000,
  });

  // 2. Intercept POST + subsequent GET /decision-nodes to delay onRefresh().
  let holdNextGet = false;
  let releaseRefresh!: () => void;
  const refreshGate = new Promise<void>((resolve) => {
    releaseRefresh = resolve;
  });
  let refreshInterceptedResolve!: () => void;
  const refreshIntercepted = new Promise<void>((resolve) => {
    refreshInterceptedResolve = resolve;
  });

  await page.route('**/api/v1/business-units/bu-alpha/decision-nodes', async (route) => {
    if (route.request().method() === 'POST') {
      holdNextGet = true;
      await route.continue();
      return;
    }
    if (route.request().method() === 'GET' && holdNextGet) {
      holdNextGet = false;
      const response = await route.fetch();
      const body = await response.text();
      refreshInterceptedResolve();
      await refreshGate;
      await route
        .fulfill({
          status: response.status(),
          headers: response.headers(),
          body,
        })
        .catch(() => {});
      return;
    }
    await route.continue();
  });

  // 3. Submit a new decision node and wait for delayed GET refresh to start.
  await page.getByTestId('node-title-input').fill('First Created Node R2');
  await page.getByTestId('node-summary-input').fill('First node summary R2');
  await page.getByTestId('node-rules-input').fill('rule-r2-a');
  await page.getByTestId('node-corner-cases-input').fill('corner-r2-a');
  await page.getByTestId('create-node-btn').click();

  await refreshIntercepted;

  // 4. While refresh is pending: submit must stay disabled, and form must already be cleared.
  await expect(page.getByTestId('create-node-btn')).toBeDisabled();
  await expect(page.getByTestId('node-title-input')).toHaveValue('');
  await expect(page.getByTestId('node-summary-input')).toHaveValue('');
  await expect(page.getByTestId('node-rules-input')).toHaveValue('');
  await expect(page.getByTestId('node-corner-cases-input')).toHaveValue('');

  // 5. Type next draft while refresh is still pending, then release refresh.
  await page.getByTestId('node-title-input').fill('second draft');
  await page.getByTestId('node-summary-input').fill('second draft summary');
  releaseRefresh();

  // 6. After refresh completes: new node is rendered, submit re-enables, and draft is intact.
  await expect(page.getByTestId('node-list')).toContainText('First Created Node R2', {
    timeout: 10_000,
  });
  await expect(page.getByTestId('create-node-btn')).toBeEnabled({ timeout: 10_000 });
  await expect(page.getByTestId('node-title-input')).toHaveValue('second draft');
  await expect(page.getByTestId('node-summary-input')).toHaveValue('second draft summary');

  expect(consoleErrors).toEqual([]);
  expect(pageErrors).toEqual([]);
});
