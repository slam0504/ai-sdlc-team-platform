import { test, expect, type Page } from '@playwright/test';
import crypto from 'node:crypto';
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

async function openGovernanceView(page: Page, navTestId: 'nav-board' | 'nav-gates') {
  const toggle = page.getByTestId('s2-nav-governance-toggle');
  await expect(toggle).toBeVisible({ timeout: 10_000 });
  if ((await toggle.getAttribute('aria-expanded')) !== 'true') {
    await toggle.click();
  }
  await page.getByTestId(navTestId).click();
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

async function createNodeAndGate1ViaApi(
  apiBaseUrl: string,
  builderToken: string,
  title: string,
): Promise<{ nodeId: string; gateId: string }> {
  const nodeRes = await fetch(`${apiBaseUrl}/api/v1/business-units/bu-alpha/decision-nodes`, {
    method: 'POST',
    headers: {
      'Content-Type': 'application/json',
      Authorization: `Bearer ${builderToken}`,
      'If-Match': '"0"',
      'Idempotency-Key': crypto.randomUUID(),
    },
    body: JSON.stringify({
      node_type: 'spec',
      title,
      summary: `Spec summary for ${title}`,
      visibility_group: 'grp-alpha-core',
      rules: [`Rule for ${title}`],
      corner_cases: [`Edge case for ${title}`],
    }),
  });
  if (nodeRes.status !== 201) {
    throw new Error(`create node failed: ${nodeRes.status} ${await nodeRes.text()}`);
  }
  const node = (await nodeRes.json()) as { node_id: string; aggregate_version: number };

  const gateRes = await fetch(`${apiBaseUrl}/api/v1/business-units/bu-alpha/gates`, {
    method: 'POST',
    headers: {
      'Content-Type': 'application/json',
      Authorization: `Bearer ${builderToken}`,
      'If-Match': '"0"',
      'Idempotency-Key': crypto.randomUUID(),
    },
    body: JSON.stringify({
      gate_id: 'Gate1',
      target_aggregate_type: 'decision_node',
      target_aggregate_id: node.node_id,
      target_aggregate_version: node.aggregate_version,
      bindings: {
        spec_manifest: `sha256:${'a'.repeat(64)}`,
        base_commit: 'deadbeefdeadbeefdeadbeefdeadbeefdeadbeef',
      },
    }),
  });
  if (gateRes.status !== 201) {
    throw new Error(`open Gate1 failed: ${gateRes.status} ${await gateRes.text()}`);
  }
  const gate = (await gateRes.json()) as { gate_decision_id: string };
  return { nodeId: node.node_id, gateId: gate.gate_decision_id };
}

test.beforeAll(async () => {
  env = await startTestEnvironment({
    schemaPrefix: 'uat_p0_e2e',
    binaryPrefix: 'uat-p0-api-server',
    seeds: [
      {
        buId: 'bu-alpha',
        title: 'ALPHA-UATP0-SEED-101',
        summary: 'Alpha baseline promise for UAT P0 E2E verification',
        visibilityGroup: 'grp-alpha-core',
        rules: ['Baseline SLA 99.95%'],
        cornerCases: ['Peak load failover'],
      },
      {
        buId: 'bu-alpha',
        title: 'ALPHA-UATP0-CONFLICT-2',
        summary: 'Second baseline node for conflict adopt latest E2E',
        visibilityGroup: 'grp-alpha-core',
        rules: ['Original rule line 1'],
        cornerCases: ['Original corner case 1'],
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

// @bdd-scenario UATP0_S01_1
// AC-ASSERT: UATP0_S01_1 User A logs in without reloading while User B creates a Plan and opens a Gate1; switching to Plans, To Answer, and Stage 1 Gate Inbox automatically refetches and displays the newly created Plan, pending question, and Gate1 card
test('UATP0_S01_1_CrossTabAutoSyncWithoutReload', async ({ browser }) => {
  if (!env) throw new Error('test environment not initialized');
  recordDataSource(
    'UATP0_S01_1',
    'uat-p0-fixes.spec.ts::UATP0_S01_1_CrossTabAutoSyncWithoutReload',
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
    // 1. Both users log in concurrently
    await loginAs(pageA, 'eason.seller@example.com', 'Eason (Seller)');
    await loginAs(pageB, 'dev.builder@example.com', 'Alex (Alpha Builder)');

    // Confirm User A starts with empty Plans list and empty To Answer before B acts
    await pageA.getByTestId('s2-nav-plans').click();
    await expect(pageA.getByTestId('s2-plans-list-view')).toBeVisible({ timeout: 10_000 });
    await expect(pageA.getByTestId('s2-plans-list-view')).toContainText('所有計畫 (0)');
    await pageA.getByTestId('s2-nav-projects').click();
    await expect(pageA.getByTestId('s2-workspace-map-svg')).toBeVisible({ timeout: 10_000 });

    // 2. User B creates a new Plan via UI and opens a Gate1 via real API
    const syncPlanPrompt = 'UATP0 Live Sync Construction Plan.\nVerify cross-tab auto refresh without F5.';
    await pageB.getByTestId('s2-nav-new-plan').click();
    await expect(pageB.getByTestId('s2-plan-prompt-input')).toBeVisible({ timeout: 10_000 });
    await pageB.getByTestId('s2-plan-prompt-input').fill(syncPlanPrompt);

    const createPlanRespPromise = pageB.waitForResponse(
      (res) =>
        res.url().endsWith('/api/v1/business-units/bu-alpha/plans') &&
        res.request().method() === 'POST',
    );
    await pageB.getByTestId('s2-create-plan-btn').click();
    const createPlanResp = await createPlanRespPromise;
    expect(createPlanResp.status()).toBe(201);
    const createdPlan = (await createPlanResp.json()) as { plan_id: string };
    const syncPlanId = createdPlan.plan_id;

    const builderToken = await devLoginApi(env.apiBaseUrl, 'dev.builder@example.com');
    const { gateId } = await createNodeAndGate1ViaApi(
      env.apiBaseUrl,
      builderToken,
      'UATP0-SYNC-GATE-NODE',
    );

    // 3. Without reloading User A's browser, User A clicks Plans -> sees new Plan & sidebar active plan
    await pageA.getByTestId('s2-nav-plans').click();
    await expect(pageA.getByTestId(`s2-plan-row-${syncPlanId}`)).toBeVisible({ timeout: 10_000 });
    await expect(pageA.getByTestId(`s2-sidebar-plan-${syncPlanId}`)).toBeVisible({
      timeout: 10_000,
    });

    // 4. User A clicks To Answer -> sees new Plan's pending question
    await pageA.getByTestId('s2-nav-to-answer').click();
    await expect(pageA.getByTestId('s2-to-answer-questions')).toContainText(
      'UATP0 Live Sync Construction Plan',
      { timeout: 10_000 },
    );

    // 5. User A opens Stage 1 Gate Inbox -> sees newly opened Gate1 card
    await openGovernanceView(pageA, 'nav-gates');
    await expect(pageA.getByTestId(`gate-card-${gateId}`)).toBeVisible({ timeout: 10_000 });

    expect(consoleErrors).toEqual([]);
    expect(pageErrors).toEqual([]);
  } finally {
    await contextA.close();
    await contextB.close();
  }
});

// @bdd-scenario UATP0_S01_2
// AC-ASSERT: UATP0_S01_2 While User A and User B both have the same NodeDetailDrawer open and User A has an unsent comment draft, User B submits a new comment and User A automatically sees it within 6 seconds without reloading while User A's draft input remains intact
test('UATP0_S01_2_NodeDrawerLiveCommentPollingPreservesDraft', async ({ browser }) => {
  if (!env) throw new Error('test environment not initialized');
  recordDataSource(
    'UATP0_S01_2',
    'uat-p0-fixes.spec.ts::UATP0_S01_2_NodeDrawerLiveCommentPollingPreservesDraft',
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

    const nodeSelector = '[data-testid^="s2-map-node-"][aria-label^="ALPHA-UATP0-SEED-101"]';
    await expect(pageA.locator(nodeSelector).first()).toBeVisible({ timeout: 10_000 });
    await expect(pageB.locator(nodeSelector).first()).toBeVisible({ timeout: 10_000 });

    await pageA.locator(nodeSelector).first().click();
    await pageB.locator(nodeSelector).first().click();

    await expect(pageA.getByTestId('s2-node-drawer')).toBeVisible({ timeout: 10_000 });
    await expect(pageB.getByTestId('s2-node-drawer')).toBeVisible({ timeout: 10_000 });

    // User A keeps an unsent draft in the comment box
    const draftA = 'User A unsent draft comment - must stay intact';
    await pageA.getByTestId('s2-node-comment-input').fill(draftA);

    // User B posts a new comment
    const commentB = 'User B live meeting comment synced via polling';
    await pageB.getByTestId('s2-node-comment-input').fill(commentB);
    await pageB.getByTestId('s2-node-comment-submit').click();
    await expect(pageB.getByTestId('s2-node-comment-list')).toContainText(commentB, {
      timeout: 10_000,
    });

    // User A must automatically receive User B's comment within 6s without closing/reloading
    await expect(pageA.getByTestId('s2-node-comment-list')).toContainText(commentB, {
      timeout: 6_000,
    });
    await expect(pageA.getByTestId('s2-node-comment-input')).toHaveValue(draftA);

    expect(consoleErrors).toEqual([]);
    expect(pageErrors).toEqual([]);
  } finally {
    await contextA.close();
    await contextB.close();
  }
});

// @bdd-scenario UATP0_S02_1
// AC-ASSERT: UATP0_S02_1 Concurrent revision triggers 409 conflict displaying s2-conflict-load-latest-btn; clicking it opens s2-conflict-diff-panel with remote latest vs local draft while preserving edit inputs, and clicking Save retries with updated If-Match returning HTTP 200
test('UATP0_S02_1_ConflictLoadLatestDiffAndRetrySuccess', async ({ browser }) => {
  if (!env) throw new Error('test environment not initialized');
  recordDataSource(
    'UATP0_S02_1',
    'uat-p0-fixes.spec.ts::UATP0_S02_1_ConflictLoadLatestDiffAndRetrySuccess',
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

    const nodeSelector = '[data-testid^="s2-map-node-"][aria-label^="ALPHA-UATP0-SEED-101"]';
    await pageA.locator(nodeSelector).first().click();
    await pageB.locator(nodeSelector).first().click();

    await expect(pageA.getByTestId('s2-node-drawer')).toBeVisible({ timeout: 10_000 });
    await expect(pageB.getByTestId('s2-node-drawer')).toBeVisible({ timeout: 10_000 });

    // Both enter edit mode on the same version
    await pageA.getByTestId('s2-node-drawer-revise-btn').click();
    await pageB.getByTestId('s2-node-drawer-revise-btn').click();

    // User A saves first
    const summaryA = 'Seller A committed remote v2 summary';
    await pageA.locator('#s2-drawer-edit-summary').fill(summaryA);
    await pageA.getByTestId('s2-node-drawer-save-btn').click();
    await expect(pageA.getByTestId('s2-node-drawer')).toContainText(summaryA, { timeout: 10_000 });
    await expect(pageA.getByTestId('s2-node-drawer')).toContainText('第 2 版');

    // User B tries to save stale v1 -> expects 409 conflict + load latest button
    const draftSummaryB = 'Builder B local merged draft summary';
    const draftRulesB = 'Builder B preserved rule line';
    await pageB.locator('#s2-drawer-edit-summary').fill(draftSummaryB);
    await pageB.locator('#s2-drawer-edit-rules').fill(draftRulesB);

    const conflictRespPromise = pageB.waitForResponse(
      (res) => res.url().includes('/decision-nodes/') && res.request().method() === 'PATCH',
    );
    await pageB.getByTestId('s2-node-drawer-save-btn').click();
    const conflictResp = await conflictRespPromise;
    expect(conflictResp.status()).toBe(409);

    const loadLatestBtn = pageB.getByTestId('s2-conflict-load-latest-btn');
    await expect(loadLatestBtn).toBeVisible({ timeout: 10_000 });
    await expect(loadLatestBtn).toContainText('載入最新版並並排比對');

    // Click load latest -> shows side-by-side diff panel without overwriting local draft
    await loadLatestBtn.click();
    const diffPanel = pageB.getByTestId('s2-conflict-diff-panel');
    await expect(diffPanel).toBeVisible({ timeout: 10_000 });
    await expect(diffPanel).toContainText(summaryA);
    await expect(diffPanel).toContainText(draftSummaryB);
    await expect(pageB.locator('#s2-drawer-edit-summary')).toHaveValue(draftSummaryB);
    await expect(pageB.locator('#s2-drawer-edit-rules')).toHaveValue(draftRulesB);

    // Retry save directly with preserved draft -> succeeds with HTTP 200 and updated version
    const retryRespPromise = pageB.waitForResponse(
      (res) => res.url().includes('/decision-nodes/') && res.request().method() === 'PATCH',
    );
    await pageB.getByTestId('s2-node-drawer-save-btn').click();
    const retryResp = await retryRespPromise;
    expect(retryResp.status()).toBe(200);

    await expect(diffPanel).toHaveCount(0);
    await expect(pageB.getByTestId('s2-node-drawer')).toContainText(draftSummaryB, {
      timeout: 10_000,
    });
    await expect(pageB.getByTestId('s2-node-drawer')).toContainText('第 3 版');

    // 409 response intentionally occurred once during test; filter that expected 409 console entry if browser logs HTTP 409
    const unexpectedConsoleErrors = consoleErrors.filter((e) => !e.includes('409'));
    expect(unexpectedConsoleErrors).toEqual([]);
    expect(pageErrors).toEqual([]);
  } finally {
    await contextA.close();
    await contextB.close();
  }
});

// @bdd-scenario UATP0_S02_2
// AC-ASSERT: UATP0_S02_2 Clicking s2-conflict-adopt-latest-btn inside s2-conflict-diff-panel immediately overwrites edit form inputs with remote latest content and closes the conflict panel
test('UATP0_S02_2_ConflictAdoptLatestOverwritesDraftAndClosesPanel', async ({ browser }) => {
  if (!env) throw new Error('test environment not initialized');
  recordDataSource(
    'UATP0_S02_2',
    'uat-p0-fixes.spec.ts::UATP0_S02_2_ConflictAdoptLatestOverwritesDraftAndClosesPanel',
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

    const nodeSelector = '[data-testid^="s2-map-node-"][aria-label^="ALPHA-UATP0-CONFLICT-2"]';
    await pageA.locator(nodeSelector).first().click();
    await pageB.locator(nodeSelector).first().click();

    await expect(pageA.getByTestId('s2-node-drawer')).toBeVisible({ timeout: 10_000 });
    await expect(pageB.getByTestId('s2-node-drawer')).toBeVisible({ timeout: 10_000 });

    await pageA.getByTestId('s2-node-drawer-revise-btn').click();
    await pageB.getByTestId('s2-node-drawer-revise-btn').click();

    // User A commits remote latest v2
    const remoteTitle = 'ALPHA-UATP0-CONFLICT-2-LATEST';
    const remoteSummary = 'Remote latest summary adopted in S02_2';
    const remoteRules = 'Remote adopted rule 1';
    await pageA.locator('#s2-drawer-edit-title').fill(remoteTitle);
    await pageA.locator('#s2-drawer-edit-summary').fill(remoteSummary);
    await pageA.locator('#s2-drawer-edit-rules').fill(remoteRules);
    await pageA.getByTestId('s2-node-drawer-save-btn').click();
    await expect(pageA.getByTestId('s2-node-drawer')).toContainText(remoteSummary, {
      timeout: 10_000,
    });

    // User B gets 409 conflict, opens diff panel, then clicks one-click adopt latest
    await pageB.locator('#s2-drawer-edit-title').fill('Stale Local Title');
    await pageB.locator('#s2-drawer-edit-summary').fill('Stale Local Summary');
    await pageB.getByTestId('s2-node-drawer-save-btn').click();

    await expect(pageB.getByTestId('s2-conflict-load-latest-btn')).toBeVisible({ timeout: 10_000 });
    await pageB.getByTestId('s2-conflict-load-latest-btn').click();
    await expect(pageB.getByTestId('s2-conflict-diff-panel')).toBeVisible({ timeout: 10_000 });

    const adoptBtn = pageB.getByTestId('s2-conflict-adopt-latest-btn');
    await expect(adoptBtn).toBeVisible();
    await expect(adoptBtn).toContainText('一鍵採用最新版');
    await adoptBtn.click();

    await expect(pageB.locator('#s2-drawer-edit-title')).toHaveValue(remoteTitle);
    await expect(pageB.locator('#s2-drawer-edit-summary')).toHaveValue(remoteSummary);
    await expect(pageB.locator('#s2-drawer-edit-rules')).toHaveValue(remoteRules);
    await expect(pageB.getByTestId('s2-conflict-diff-panel')).toHaveCount(0);

    const unexpectedConsoleErrors = consoleErrors.filter((e) => !e.includes('409'));
    expect(unexpectedConsoleErrors).toEqual([]);
    expect(pageErrors).toEqual([]);
  } finally {
    await contextA.close();
    await contextB.close();
  }
});

// @bdd-scenario UATP0_S03_1
// AC-ASSERT: UATP0_S03_1 Read-only auditor sees board-readonly-notice without create forms on Stage 1 Decision Board, and sees gate-readonly-notice without open-gate-btn plus disabled approve/reject buttons with notice on Stage 1 Gate Inbox
test('UATP0_S03_1_AuditorReadOnlyStage1BoardAndGateInbox', async ({ page }) => {
  if (!env) throw new Error('test environment not initialized');
  recordDataSource(
    'UATP0_S03_1',
    'uat-p0-fixes.spec.ts::UATP0_S03_1_AuditorReadOnlyStage1BoardAndGateInbox',
    'Playwright Chromium headless against real Go cmd/server + PostgreSQL 16 + React Vite SPA',
  );

  const consoleErrors: string[] = [];
  const pageErrors: string[] = [];
  page.on('console', (msg) => {
    if (msg.type() === 'error') consoleErrors.push(msg.text());
  });
  page.on('pageerror', (err) => pageErrors.push(err.message));

  const builderToken = await devLoginApi(env.apiBaseUrl, 'dev.builder@example.com');
  const { gateId } = await createNodeAndGate1ViaApi(
    env.apiBaseUrl,
    builderToken,
    'UATP0-AUDITOR-GUARD-NODE',
  );

  await loginAs(page, 'audit.viewer@example.com', 'Riley (Auditor)');

  // 1. Stage 1 Decision Board: create forms hidden, board-readonly-notice visible
  await openGovernanceView(page, 'nav-board');
  await expect(page.getByTestId('board-readonly-notice')).toBeVisible({ timeout: 10_000 });
  await expect(page.getByTestId('create-node-btn')).toHaveCount(0);
  await expect(page.locator('#edge-source-select')).toHaveCount(0);
  await expect(page.getByTestId('node-list')).toContainText('ALPHA-UATP0-SEED-101');

  // 2. Stage 1 Gate Inbox: open gate form hidden, gate-readonly-notice visible, approve/reject disabled with notice
  await openGovernanceView(page, 'nav-gates');
  await expect(page.getByTestId('gate-readonly-notice')).toBeVisible({ timeout: 10_000 });
  await expect(page.getByTestId('open-gate-btn')).toHaveCount(0);
  await expect(page.getByTestId(`gate-card-${gateId}`)).toBeVisible({ timeout: 10_000 });
  await expect(page.getByTestId(`approve-gate-${gateId}`)).toBeDisabled();
  await expect(page.getByTestId(`reject-gate-${gateId}`)).toBeDisabled();
  await expect(page.getByTestId(`gate-authz-notice-${gateId}`)).toBeVisible();
  await expect(page.getByTestId(`gate-authz-notice-${gateId}`)).toContainText(/唯讀|無權簽核/);

  expect(consoleErrors).toEqual([]);
  expect(pageErrors).toEqual([]);
});

// @bdd-scenario UATP0_S03_2
// AC-ASSERT: UATP0_S03_2 Stage 1 Gate Inbox disables approve/reject with SoD notice for gate author, disables with role-insufficient notice for unauthorized seller, and enables approval to active state for eligible non-author bu_owner
test('UATP0_S03_2_Stage1GateInboxSoDAndRoleAuthzGuardrails', async ({ page }) => {
  if (!env) throw new Error('test environment not initialized');
  recordDataSource(
    'UATP0_S03_2',
    'uat-p0-fixes.spec.ts::UATP0_S03_2_Stage1GateInboxSoDAndRoleAuthzGuardrails',
    'Playwright Chromium headless against real Go cmd/server + PostgreSQL 16 + React Vite SPA',
  );

  const consoleErrors: string[] = [];
  const pageErrors: string[] = [];
  page.on('console', (msg) => {
    if (msg.type() === 'error') consoleErrors.push(msg.text());
  });
  page.on('pageerror', (err) => pageErrors.push(err.message));

  const builderToken = await devLoginApi(env.apiBaseUrl, 'dev.builder@example.com');
  const { gateId } = await createNodeAndGate1ViaApi(
    env.apiBaseUrl,
    builderToken,
    'UATP0-SOD-GUARD-NODE',
  );

  // 1. Gate author (dev.builder@example.com) sees SoD block on own Gate1
  await loginAs(page, 'dev.builder@example.com', 'Alex (Alpha Builder)');
  await openGovernanceView(page, 'nav-gates');
  await expect(page.getByTestId(`gate-card-${gateId}`)).toBeVisible({ timeout: 10_000 });
  await expect(page.getByTestId(`approve-gate-${gateId}`)).toBeDisabled();
  await expect(page.getByTestId(`reject-gate-${gateId}`)).toBeDisabled();
  await expect(page.getByTestId(`gate-authz-notice-${gateId}`)).toContainText('職責分離');

  // 2. Unauthorized role (eason.seller@example.com) sees insufficient role notice on Gate1
  await page.getByTestId('logout-btn').click();
  await loginAs(page, 'eason.seller@example.com', 'Eason (Seller)');
  await openGovernanceView(page, 'nav-gates');
  await expect(page.getByTestId(`gate-card-${gateId}`)).toBeVisible({ timeout: 10_000 });
  await expect(page.getByTestId(`approve-gate-${gateId}`)).toBeDisabled();
  await expect(page.getByTestId(`reject-gate-${gateId}`)).toBeDisabled();
  await expect(page.getByTestId(`gate-authz-notice-${gateId}`)).toContainText('角色權限不足');

  // 3. Eligible non-author (uria.buowner@example.com) can approve Gate1 cleanly
  await page.getByTestId('logout-btn').click();
  await loginAs(page, 'uria.buowner@example.com', 'Uria (BU Owner)');
  await openGovernanceView(page, 'nav-gates');
  await expect(page.getByTestId(`gate-card-${gateId}`)).toBeVisible({ timeout: 10_000 });
  await expect(page.getByTestId(`gate-authz-notice-${gateId}`)).toHaveCount(0);
  await expect(page.getByTestId(`approve-gate-${gateId}`)).toBeEnabled();
  await expect(page.getByTestId(`reject-gate-${gateId}`)).toBeEnabled();

  await page.getByTestId(`approve-gate-${gateId}`).click();
  await expect(page.getByTestId(`gate-card-${gateId}`)).toContainText('active', { timeout: 10_000 });

  expect(consoleErrors).toEqual([]);
  expect(pageErrors).toEqual([]);
});
