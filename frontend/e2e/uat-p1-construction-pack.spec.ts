import { test, expect, type Page } from '@playwright/test';
import fs from 'node:fs';
import path from 'node:path';
import { startTestEnvironment, type TestEnvironment } from './helpers/test-server';

let env: TestEnvironment | null = null;
let baseUrl = '';

function recordDataSource(caseId: string, testId: string, detail: string) {
  const acRunDir = process.env.AC_RUN_DIR;
  if (!acRunDir) return;
  fs.mkdirSync(acRunDir, { recursive: true });
  fs.appendFileSync(
    path.join(acRunDir, 'data-sources.jsonl'),
    JSON.stringify({ case: caseId, test: testId, mode: 'fake', detail }) + '\n',
    'utf-8',
  );
}

async function loginAs(page: Page, email: string, expectedDisplayName: string) {
  await page.goto(baseUrl, { waitUntil: 'domcontentloaded' });
  await expect(page.getByTestId('login-email-input')).toBeVisible({ timeout: 10_000 });
  await page.getByTestId('login-email-input').fill(email);
  await page.getByTestId('login-submit-btn').click();
  await expect(page.getByTestId('s2-workspace-shell')).toBeVisible({ timeout: 10_000 });
  await expect(page.locator('header.s2-topbar')).toContainText(expectedDisplayName, {
    timeout: 10_000,
  });
}

async function devLoginApi(apiBaseUrl: string, email: string): Promise<string> {
  const res = await fetch(`${apiBaseUrl}/api/v1/auth/dev-login`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ email }),
  });
  if (res.status !== 200) {
    throw new Error(`dev-login ${email} failed: ${res.status} ${await res.text()}`);
  }
  return ((await res.json()) as { access_token: string }).access_token;
}

async function openGovernanceGates(page: Page) {
  const toggle = page.getByTestId('s2-nav-governance-toggle');
  await expect(toggle).toBeVisible({ timeout: 10_000 });
  if ((await toggle.getAttribute('aria-expanded')) !== 'true') {
    await toggle.click();
  }
  await page.getByTestId('nav-gates').click();
  await expect(page.getByTestId('gate-id-select')).toBeVisible({ timeout: 10_000 });
}

test.beforeAll(async () => {
  env = await startTestEnvironment({
    schemaPrefix: 'uat_p1_e2e',
    binaryPrefix: 'uat-p1-api-server',
    seeds: [
      {
        buId: 'bu-alpha',
        title: 'ALPHA-UATP1-SEED-101',
        summary: 'Alpha baseline promise for UAT P1 E2E verification',
        visibilityGroup: 'grp-alpha-core',
        rules: ['Baseline SLA 99.95%'],
        cornerCases: ['Peak load failover'],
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

// @bdd-scenario UATP1_S01_1
// AC-ASSERT: UATP1_S01_1 Selecting construction_epc in s2-domain-pack-select creates a Plan with construction three-tier questionnaire options (turnkey_epc, permit_diaphragm, bim_clash) rather than SaaS options, reaches ready status, and renders the Impact Mindmap
test('UATP1_S01_1_ConstructionDomainPackPlanAndThreeTierQuestions', async ({ page }) => {
  if (!env) throw new Error('test environment not initialized');
  recordDataSource(
    'UATP1_S01_1',
    'uat-p1-construction-pack.spec.ts::UATP1_S01_1_ConstructionDomainPackPlanAndThreeTierQuestions',
    'Playwright Chromium against real Go cmd/server + PostgreSQL 16 + React Vite SPA',
  );

  const consoleErrors: string[] = [];
  const pageErrors: string[] = [];
  page.on('console', (msg) => {
    if (msg.type() === 'error') consoleErrors.push(msg.text());
  });
  page.on('pageerror', (err) => pageErrors.push(err.message));

  await loginAs(page, 'eason.seller@example.com', 'Eason (Seller)');
  await page.getByTestId('s2-nav-new-plan').click();

  const domainSelect = page.getByTestId('s2-domain-pack-select');
  await expect(domainSelect).toBeVisible({ timeout: 10_000 });
  await domainSelect.selectOption('construction_epc');

  await page
    .getByTestId('s2-plan-prompt-input')
    .fill('信義區 A7 商辦大樓統包工程建照與連續壁開挖施工計畫');

  const createPlanResPromise = page.waitForResponse(
    (res) =>
      res.url().endsWith('/api/v1/business-units/bu-alpha/plans') &&
      res.request().method() === 'POST',
  );
  await page.getByTestId('s2-create-plan-btn').click();
  const createPlanRes = await createPlanResPromise;
  expect(createPlanRes.status()).toBe(201);
  const createdPlan = (await createPlanRes.json()) as { domain_pack?: string };
  expect(createdPlan.domain_pack).toBe('construction_epc');

  // Business layer: construction options present, SaaS options absent
  const bizCard = page.locator('[data-testid^="s2-question-card-"][data-layer="business"]').first();
  await expect(bizCard).toBeVisible({ timeout: 10_000 });
  const bizQId = (await bizCard.getAttribute('data-question-id')) || '';
  expect(bizQId).toContain('-q-biz-1');
  await expect(page.getByTestId(`s2-q-opt-${bizQId}-turnkey_epc`)).toBeVisible();
  await expect(page.getByTestId(`s2-q-opt-${bizQId}-public_bid`)).toBeVisible();
  await expect(page.getByTestId(`s2-q-opt-${bizQId}-joint_venture`)).toBeVisible();
  await expect(page.getByTestId(`s2-q-opt-${bizQId}-smb`)).toHaveCount(0);

  await page.getByTestId(`s2-q-opt-${bizQId}-turnkey_epc`).check();
  await page.getByTestId(`s2-q-submit-${bizQId}`).click();

  // Product layer: construction options present, SaaS options absent
  const prodCard = page.locator('[data-testid^="s2-question-card-"][data-layer="product"]').first();
  await expect(prodCard).toBeVisible({ timeout: 10_000 });
  const prodQId = (await prodCard.getAttribute('data-question-id')) || '';
  expect(prodQId).toContain('-q-prod-1');
  await expect(page.getByTestId(`s2-q-opt-${prodQId}-permit_diaphragm`)).toBeVisible();
  await expect(page.getByTestId(`s2-q-opt-${prodQId}-steel_mep`)).toBeVisible();
  await expect(page.getByTestId(`s2-q-opt-${prodQId}-green_cert_handover`)).toBeVisible();
  await expect(page.getByTestId(`s2-q-opt-${prodQId}-canary`)).toHaveCount(0);

  await page.getByTestId(`s2-q-opt-${prodQId}-permit_diaphragm`).check();
  await page.getByTestId(`s2-q-submit-${prodQId}`).click();

  // Technical layer: construction options present, SaaS options absent
  const techCard = page
    .locator('[data-testid^="s2-question-card-"][data-layer="technical"]')
    .first();
  await expect(techCard).toBeVisible({ timeout: 10_000 });
  const techQId = (await techCard.getAttribute('data-question-id')) || '';
  expect(techQId).toContain('-q-tech-1');
  await expect(page.getByTestId(`s2-q-opt-${techQId}-bim_clash`)).toBeVisible();
  await expect(page.getByTestId(`s2-q-opt-${techQId}-seismic_structure`)).toBeVisible();
  await expect(page.getByTestId(`s2-q-opt-${techQId}-change_order_subcontract`)).toBeVisible();
  await expect(page.getByTestId(`s2-q-opt-${techQId}-api`)).toHaveCount(0);

  await page.getByTestId(`s2-q-opt-${techQId}-bim_clash`).check();
  await page.getByTestId(`s2-q-submit-${techQId}`).click();

  await expect(page.getByTestId('s2-plan-status')).toHaveAttribute('data-status', 'ready', {
    timeout: 10_000,
  });
  await expect(page.getByTestId('s2-impact-mindmap')).toBeVisible({ timeout: 10_000 });

  expect(consoleErrors).toEqual([]);
  expect(pageErrors).toEqual([]);
});

// @bdd-scenario UATP1_S01_2
// AC-ASSERT: UATP1_S01_2 Keeping default software_saas domain pack preserves legacy SaaS questionnaire option IDs (smb/ent, canary/runbook, api/database) across all three tiers
test('UATP1_S01_2_DefaultSoftwareSaasDomainPackBackwardCompatibility', async ({ page }) => {
  if (!env) throw new Error('test environment not initialized');
  recordDataSource(
    'UATP1_S01_2',
    'uat-p1-construction-pack.spec.ts::UATP1_S01_2_DefaultSoftwareSaasDomainPackBackwardCompatibility',
    'Playwright Chromium against real Go cmd/server + PostgreSQL 16 + React Vite SPA',
  );

  const consoleErrors: string[] = [];
  const pageErrors: string[] = [];
  page.on('console', (msg) => {
    if (msg.type() === 'error') consoleErrors.push(msg.text());
  });
  page.on('pageerror', (err) => pageErrors.push(err.message));

  await loginAs(page, 'eason.seller@example.com', 'Eason (Seller)');
  await page.getByTestId('s2-nav-new-plan').click();

  const domainSelect = page.getByTestId('s2-domain-pack-select');
  await expect(domainSelect).toBeVisible({ timeout: 10_000 });
  await expect(domainSelect).toHaveValue('software_saas');

  await page.getByTestId('s2-plan-prompt-input').fill('SaaS SAML SSO Preflight Verification Plan');
  await page.getByTestId('s2-create-plan-btn').click();

  const bizCard = page.locator('[data-testid^="s2-question-card-"][data-layer="business"]').first();
  await expect(bizCard).toBeVisible({ timeout: 10_000 });
  const bizQId = (await bizCard.getAttribute('data-question-id')) || '';
  await expect(page.getByTestId(`s2-q-opt-${bizQId}-smb`)).toBeVisible();
  await expect(page.getByTestId(`s2-q-opt-${bizQId}-ent`)).toBeVisible();
  await page.getByTestId(`s2-q-opt-${bizQId}-smb`).check();
  await page.getByTestId(`s2-q-submit-${bizQId}`).click();

  const prodCard = page.locator('[data-testid^="s2-question-card-"][data-layer="product"]').first();
  await expect(prodCard).toBeVisible({ timeout: 10_000 });
  const prodQId = (await prodCard.getAttribute('data-question-id')) || '';
  await expect(page.getByTestId(`s2-q-opt-${prodQId}-canary`)).toBeVisible();
  await expect(page.getByTestId(`s2-q-opt-${prodQId}-runbook`)).toBeVisible();
  await page.getByTestId(`s2-q-opt-${prodQId}-canary`).check();
  await page.getByTestId(`s2-q-submit-${prodQId}`).click();

  const techCard = page
    .locator('[data-testid^="s2-question-card-"][data-layer="technical"]')
    .first();
  await expect(techCard).toBeVisible({ timeout: 10_000 });
  const techQId = (await techCard.getAttribute('data-question-id')) || '';
  await expect(page.getByTestId(`s2-q-opt-${techQId}-api`)).toBeVisible();
  await expect(page.getByTestId(`s2-q-opt-${techQId}-database`)).toBeVisible();
  await page.getByTestId(`s2-q-opt-${techQId}-api`).check();
  await page.getByTestId(`s2-q-submit-${techQId}`).click();

  await expect(page.getByTestId('s2-plan-status')).toHaveAttribute('data-status', 'ready', {
    timeout: 10_000,
  });

  expect(consoleErrors).toEqual([]);
  expect(pageErrors).toEqual([]);
});

// @bdd-scenario UATP1_S02_1
// AC-ASSERT: UATP1_S02_1 Opening promise_change and Gate1 via structured GateInboxView fields without expanding raw JSON succeeds with HTTP 201 and displays gate-exec-summary without margin warning for 14.5%
test('UATP1_S02_1_GateStructuredFormAndExecutiveDecisionCard', async ({ page }) => {
  if (!env) throw new Error('test environment not initialized');
  recordDataSource(
    'UATP1_S02_1',
    'uat-p1-construction-pack.spec.ts::UATP1_S02_1_GateStructuredFormAndExecutiveDecisionCard',
    'Playwright Chromium against real Go cmd/server + PostgreSQL 16 + React Vite SPA',
  );

  const consoleErrors: string[] = [];
  const pageErrors: string[] = [];
  page.on('console', (msg) => {
    if (msg.type() === 'error') consoleErrors.push(msg.text());
  });
  page.on('pageerror', (err) => pageErrors.push(err.message));

  await loginAs(page, 'dev.builder@example.com', 'Alex (Alpha Builder)');
  await openGovernanceGates(page);

  // Select promise_change and verify JSON textarea remains collapsed by default
  await page.getByTestId('gate-id-select').selectOption('promise_change');
  await expect(page.getByTestId('gate-bindings-input')).toBeHidden();

  await page.getByTestId('gate-field-promise_version_digest').fill(`sha256:${'1'.repeat(64)}`);
  await page.getByTestId('gate-field-impact_graph_digest').fill(`sha256:${'2'.repeat(64)}`);
  await page.getByTestId('gate-field-why_context_snapshot').fill(`sha256:${'3'.repeat(64)}`);
  await page.getByTestId('gate-field-contract_amount').fill('850000000');
  await page.getByTestId('gate-field-margin_pct').fill('14.5%');
  await page.getByTestId('gate-field-schedule_days').fill('24個月');

  const openPromiseResPromise = page.waitForResponse(
    (res) =>
      res.url().endsWith('/api/v1/business-units/bu-alpha/gates') &&
      res.request().method() === 'POST',
  );
  await page.getByTestId('open-gate-btn').click();
  const openPromiseRes = await openPromiseResPromise;
  expect(openPromiseRes.status()).toBe(201);
  const createdPromiseGate = (await openPromiseRes.json()) as { gate_decision_id: string };

  const execSummary = page.getByTestId(`gate-exec-summary-${createdPromiseGate.gate_decision_id}`);
  await expect(execSummary).toBeVisible({ timeout: 10_000 });
  await expect(execSummary).toContainText('850000000');
  await expect(execSummary).toContainText('14.5%');
  await expect(execSummary).toContainText('24個月');
  await expect(
    page.getByTestId(`gate-margin-warning-${createdPromiseGate.gate_decision_id}`),
  ).toHaveCount(0);

  // Also verify Gate1 structured fields open with HTTP 201 without manual JSON
  await page.getByTestId('gate-id-select').selectOption('Gate1');
  await page.getByTestId('gate-field-spec_manifest').fill(`sha256:${'4'.repeat(64)}`);
  await page.getByTestId('gate-field-base_commit').fill('a'.repeat(40));

  const openGate1ResPromise = page.waitForResponse(
    (res) =>
      res.url().endsWith('/api/v1/business-units/bu-alpha/gates') &&
      res.request().method() === 'POST',
  );
  await page.getByTestId('open-gate-btn').click();
  const openGate1Res = await openGate1ResPromise;
  expect(openGate1Res.status()).toBe(201);

  expect(consoleErrors).toEqual([]);
  expect(pageErrors).toEqual([]);
});

// @bdd-scenario UATP1_S02_2
// AC-ASSERT: UATP1_S02_2 Entering 9.5% margin displays gate-margin-warning with 12% redline notice, and expanding gate-bindings-json-toggle exposes synced gate-bindings-input for backward-compatible manual JSON editing
test('UATP1_S02_2_GateMarginRedlineWarningAndJsonToggleCompatibility', async ({ page }) => {
  if (!env) throw new Error('test environment not initialized');
  recordDataSource(
    'UATP1_S02_2',
    'uat-p1-construction-pack.spec.ts::UATP1_S02_2_GateMarginRedlineWarningAndJsonToggleCompatibility',
    'Playwright Chromium against real Go cmd/server + PostgreSQL 16 + React Vite SPA',
  );

  const consoleErrors: string[] = [];
  const pageErrors: string[] = [];
  page.on('console', (msg) => {
    if (msg.type() === 'error') consoleErrors.push(msg.text());
  });
  page.on('pageerror', (err) => pageErrors.push(err.message));

  await loginAs(page, 'dev.builder@example.com', 'Alex (Alpha Builder)');
  await openGovernanceGates(page);

  await page.getByTestId('gate-id-select').selectOption('promise_change');
  await page.getByTestId('gate-field-promise_version_digest').fill(`sha256:${'5'.repeat(64)}`);
  await page.getByTestId('gate-field-impact_graph_digest').fill(`sha256:${'6'.repeat(64)}`);
  await page.getByTestId('gate-field-why_context_snapshot').fill(`sha256:${'7'.repeat(64)}`);
  await page.getByTestId('gate-field-contract_amount').fill('500000000');
  await page.getByTestId('gate-field-margin_pct').fill('9.5%');
  await page.getByTestId('gate-field-schedule_days').fill('18個月');
  await page.getByTestId('gate-field-change_order_amount').fill('25000000');

  // Expand advanced JSON toggle and confirm auto-synced JSON + manual override compatibility
  await page.getByTestId('gate-bindings-json-toggle').locator('summary').click();
  const jsonInput = page.getByTestId('gate-bindings-input');
  await expect(jsonInput).toBeVisible({ timeout: 5_000 });
  const syncedJson = JSON.parse(await jsonInput.inputValue()) as Record<string, string>;
  expect(syncedJson.margin_pct).toBe('9.5%');
  expect(syncedJson.change_order_amount).toBe('25000000');

  syncedJson.change_order_amount = '30000000';
  await jsonInput.fill(JSON.stringify(syncedJson, null, 2));

  const openResPromise = page.waitForResponse(
    (res) =>
      res.url().endsWith('/api/v1/business-units/bu-alpha/gates') &&
      res.request().method() === 'POST',
  );
  await page.getByTestId('open-gate-btn').click();
  const openRes = await openResPromise;
  expect(openRes.status()).toBe(201);
  const created = (await openRes.json()) as { gate_decision_id: string };

  const execSummary = page.getByTestId(`gate-exec-summary-${created.gate_decision_id}`);
  await expect(execSummary).toBeVisible({ timeout: 10_000 });
  await expect(execSummary).toContainText('9.5%');
  await expect(execSummary).toContainText('30000000');

  const marginWarning = page.getByTestId(`gate-margin-warning-${created.gate_decision_id}`);
  await expect(marginWarning).toBeVisible({ timeout: 10_000 });
  await expect(marginWarning).toContainText('低於 12% 毛利紅線');

  expect(consoleErrors).toEqual([]);
  expect(pageErrors).toEqual([]);
});

// @bdd-scenario UATP1_S03_1
// AC-ASSERT: UATP1_S03_1 User A posts in Quick Chat and User B automatically sees the shared question and AI answer in s2-quick-chat-thread without reload; cross-BU and auditor writes to meeting-chat return HTTP 403
test('UATP1_S03_1_SharedMeetingQuickChatAndCrossBuIsolation', async ({ browser }) => {
  if (!env) throw new Error('test environment not initialized');
  recordDataSource(
    'UATP1_S03_1',
    'uat-p1-construction-pack.spec.ts::UATP1_S03_1_SharedMeetingQuickChatAndCrossBuIsolation',
    'Playwright multi-context Chromium against real Go cmd/server + PostgreSQL 16 + React Vite SPA',
  );

  const contextA = await browser.newContext();
  const contextB = await browser.newContext();
  const pageA = await contextA.newPage();
  const pageB = await contextB.newPage();

  const consoleErrors: string[] = [];
  const pageErrors: string[] = [];
  for (const p of [pageA, pageB]) {
    p.on('console', (msg) => {
      if (msg.type() === 'error') consoleErrors.push(msg.text());
    });
    p.on('pageerror', (err) => pageErrors.push(err.message));
  }

  try {
    await loginAs(pageA, 'eason.seller@example.com', 'Eason (Seller)');
    await loginAs(pageB, 'dev.builder@example.com', 'Alex (Alpha Builder)');

    await pageA.getByTestId('s2-nav-quick-chat').click();
    await pageB.getByTestId('s2-nav-quick-chat').click();

    await expect(pageA.getByTestId('s2-quick-chat-thread')).toBeVisible({ timeout: 10_000 });
    await expect(pageB.getByTestId('s2-quick-chat-thread')).toBeVisible({ timeout: 10_000 });

    const sharedQuestion = `ALPHA-UATP1-SEED-101 專案會議確認事項 ${Date.now()}`;
    await pageA.getByTestId('s2-quick-chat-input').fill(sharedQuestion);
    const postResPromise = pageA.waitForResponse(
      (res) =>
        res.url().includes('/api/v1/business-units/bu-alpha/meeting-chat') &&
        res.request().method() === 'POST',
    );
    await pageA.getByTestId('s2-quick-chat-submit').click();
    const postRes = await postResPromise;
    expect(postRes.status()).toBe(201);

    await expect(pageA.getByTestId('s2-quick-chat-answer')).toBeVisible({ timeout: 10_000 });
    await expect(pageA.getByTestId('s2-quick-chat-thread')).toContainText(sharedQuestion);

    // User B receives the shared Q&A automatically via background polling without page reload
    await expect(pageB.getByTestId('s2-quick-chat-thread')).toContainText(sharedQuestion, {
      timeout: 10_000,
    });
    await expect(pageB.getByTestId('s2-quick-chat-thread')).toContainText('Eason (Seller)', {
      timeout: 10_000,
    });

    // Cross-BU and auditor write isolation checks
    const betaToken = await devLoginApi(env.apiBaseUrl, 'beta.builder@example.com');
    const crossGetRes = await fetch(
      `${env.apiBaseUrl}/api/v1/business-units/bu-alpha/meeting-chat`,
      { headers: { Authorization: `Bearer ${betaToken}` } },
    );
    expect(crossGetRes.status).toBe(403);

    const crossPostRes = await fetch(
      `${env.apiBaseUrl}/api/v1/business-units/bu-alpha/meeting-chat`,
      {
        method: 'POST',
        headers: {
          'Content-Type': 'application/json',
          Authorization: `Bearer ${betaToken}`,
        },
        body: JSON.stringify({ question: 'Cross-BU leak probe' }),
      },
    );
    expect(crossPostRes.status).toBe(403);

    const auditorToken = await devLoginApi(env.apiBaseUrl, 'audit.viewer@example.com');
    const auditorPostRes = await fetch(
      `${env.apiBaseUrl}/api/v1/business-units/bu-alpha/meeting-chat`,
      {
        method: 'POST',
        headers: {
          'Content-Type': 'application/json',
          Authorization: `Bearer ${auditorToken}`,
        },
        body: JSON.stringify({ question: 'Auditor write probe' }),
      },
    );
    expect(auditorPostRes.status).toBe(403);

    expect(consoleErrors).toEqual([]);
    expect(pageErrors).toEqual([]);
  } finally {
    await contextA.close();
    await contextB.close();
  }
});

// @bdd-scenario UATP1_S03_2
// AC-ASSERT: UATP1_S03_2 Entering and exiting revision mode in NodeDetailDrawer updates User B's s2-drawer-presence-bar in real time without reload; auditor editing and cross-BU presence calls return HTTP 403
test('UATP1_S03_2_NodeDrawerLivePresenceAndAuthzBoundaries', async ({ browser }) => {
  if (!env) throw new Error('test environment not initialized');
  recordDataSource(
    'UATP1_S03_2',
    'uat-p1-construction-pack.spec.ts::UATP1_S03_2_NodeDrawerLivePresenceAndAuthzBoundaries',
    'Playwright multi-context Chromium against real Go cmd/server + PostgreSQL 16 + React Vite SPA',
  );

  const contextA = await browser.newContext();
  const contextB = await browser.newContext();
  const pageA = await contextA.newPage();
  const pageB = await contextB.newPage();

  const consoleErrors: string[] = [];
  const pageErrors: string[] = [];
  for (const p of [pageA, pageB]) {
    p.on('console', (msg) => {
      if (msg.type() === 'error') consoleErrors.push(msg.text());
    });
    p.on('pageerror', (err) => pageErrors.push(err.message));
  }

  try {
    await loginAs(pageA, 'eason.seller@example.com', 'Eason (Seller)');
    await loginAs(pageB, 'dev.builder@example.com', 'Alex (Alpha Builder)');

    const nodeSelectorA = pageA
      .locator('[data-testid^="s2-map-node-"][aria-label^="ALPHA-UATP1-SEED-101"]')
      .first();
    const nodeSelectorB = pageB
      .locator('[data-testid^="s2-map-node-"][aria-label^="ALPHA-UATP1-SEED-101"]')
      .first();

    await expect(nodeSelectorA).toBeVisible({ timeout: 10_000 });
    await expect(nodeSelectorB).toBeVisible({ timeout: 10_000 });

    const nodeTestId = (await nodeSelectorA.getAttribute('data-testid')) || '';
    const nodeId = nodeTestId.replace('s2-map-node-', '');
    expect(nodeId.length).toBeGreaterThan(0);

    await nodeSelectorA.click();
    await nodeSelectorB.click();

    await expect(pageA.getByTestId('s2-drawer-presence-bar')).toBeVisible({ timeout: 10_000 });
    await expect(pageB.getByTestId('s2-drawer-presence-bar')).toBeVisible({ timeout: 10_000 });

    // User A enters edit mode -> User B sees "編輯中" for Eason within 6s without reload
    await pageA.getByTestId('s2-node-drawer-revise-btn').click();
    await expect(pageB.getByTestId('s2-drawer-presence-bar')).toContainText('Eason (Seller)', {
      timeout: 6_000,
    });
    await expect(pageB.getByTestId('s2-drawer-presence-bar')).toContainText('編輯中', {
      timeout: 6_000,
    });

    // User A cancels edit mode -> User B sees "編輯中" disappear and revert to "檢視中"
    await pageA.getByTestId('s2-node-drawer-revise-btn').click();
    await expect(pageB.getByTestId('s2-drawer-presence-bar')).not.toContainText('編輯中', {
      timeout: 6_000,
    });
    await expect(pageB.getByTestId('s2-drawer-presence-bar')).toContainText('檢視中', {
      timeout: 6_000,
    });

    // Permission boundaries: auditor editing and cross-BU presence return HTTP 403
    const auditorToken = await devLoginApi(env.apiBaseUrl, 'audit.viewer@example.com');
    const auditorEditRes = await fetch(
      `${env.apiBaseUrl}/api/v1/business-units/bu-alpha/decision-nodes/${encodeURIComponent(nodeId)}/presence`,
      {
        method: 'PUT',
        headers: {
          'Content-Type': 'application/json',
          Authorization: `Bearer ${auditorToken}`,
        },
        body: JSON.stringify({ mode: 'editing' }),
      },
    );
    expect(auditorEditRes.status).toBe(403);

    const betaToken = await devLoginApi(env.apiBaseUrl, 'beta.builder@example.com');
    const crossGetRes = await fetch(
      `${env.apiBaseUrl}/api/v1/business-units/bu-alpha/decision-nodes/${encodeURIComponent(nodeId)}/presence`,
      { headers: { Authorization: `Bearer ${betaToken}` } },
    );
    expect(crossGetRes.status).toBe(403);

    const crossPutRes = await fetch(
      `${env.apiBaseUrl}/api/v1/business-units/bu-alpha/decision-nodes/${encodeURIComponent(nodeId)}/presence`,
      {
        method: 'PUT',
        headers: {
          'Content-Type': 'application/json',
          Authorization: `Bearer ${betaToken}`,
        },
        body: JSON.stringify({ mode: 'viewing' }),
      },
    );
    expect(crossPutRes.status).toBe(403);

    expect(consoleErrors).toEqual([]);
    expect(pageErrors).toEqual([]);
  } finally {
    await contextA.close();
    await contextB.close();
  }
});
