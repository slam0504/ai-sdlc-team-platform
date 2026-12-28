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
    JSON.stringify({ case: caseId, test: testId, mode: 'real-server', detail }) + '\n',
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

async function createAndClarifyPlanToReady(page: Page, promptText: string): Promise<string> {
  await page.getByTestId('s2-nav-new-plan').click();
  await expect(page.getByTestId('s2-plan-prompt-input')).toBeVisible({ timeout: 10_000 });
  await page.getByTestId('s2-plan-prompt-input').fill(promptText);

  const createPlanResPromise = page.waitForResponse(
    (res) =>
      res.url().endsWith('/api/v1/business-units/bu-alpha/plans') &&
      res.request().method() === 'POST',
  );
  await page.getByTestId('s2-create-plan-btn').click();
  const createPlanRes = await createPlanResPromise;
  expect(createPlanRes.status()).toBe(201);
  const createdPlan = (await createPlanRes.json()) as { plan_id: string };
  const planId = createdPlan.plan_id;

  // Before applying (clarifying): delegation card shows pre-apply hint and NO delegate button
  await expect(page.getByTestId('s2-delegation-card')).toBeVisible({ timeout: 10_000 });
  await expect(page.getByTestId('s2-delegation-preapply-hint')).toBeVisible();
  await expect(page.getByTestId('s2-create-delegation-btn')).toHaveCount(0);

  // Answer required questions across business -> product -> technical
  await page.getByTestId(`s2-q-opt-${planId}-q-biz-1-ent`).check();
  await page.getByTestId(`s2-q-submit-${planId}-q-biz-1`).click();
  await expect(page.getByTestId(`s2-question-card-${planId}-q-prod-1`)).toBeVisible({
    timeout: 10_000,
  });

  await page.getByTestId(`s2-q-opt-${planId}-q-prod-1-canary`).check();
  await page.getByTestId(`s2-q-submit-${planId}-q-prod-1`).click();
  await expect(page.getByTestId(`s2-question-card-${planId}-q-tech-1`)).toBeVisible({
    timeout: 10_000,
  });

  await page.getByTestId(`s2-q-opt-${planId}-q-tech-1-api`).check();
  await page.getByTestId(`s2-q-submit-${planId}-q-tech-1`).click();
  await expect(page.getByTestId('s2-plan-status')).toHaveAttribute('data-status', 'ready', {
    timeout: 10_000,
  });

  // In ready status (not applied yet): still shows pre-apply hint and NO delegate button
  await expect(page.getByTestId('s2-delegation-preapply-hint')).toBeVisible();
  await expect(page.getByTestId('s2-create-delegation-btn')).toHaveCount(0);

  return planId;
}

test.beforeAll(async () => {
  env = await startTestEnvironment({
    schemaPrefix: 'pah_e2e',
    binaryPrefix: 'pah-api-server',
    seeds: [
      {
        buId: 'bu-alpha',
        title: 'ALPHA-PAH-SEED-101',
        summary: 'Alpha baseline promise for plan-agent-handoff E2E',
        visibilityGroup: 'grp-alpha-core',
        rules: ['Baseline SLA 99.95%'],
        cornerCases: ['Plan delegation onboarding and live status updates'],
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

// @bdd-scenario:PAH_UC6_1
// AC-ASSERT: PAH_UC6_1 DelegationCard enforces pre-apply & pending-gate lock ("待簽核完成後可委派"), provides onboarding navigation to Agent Bridge, creates zero-plaintext-PAT handoff with copyable command, retains delegated applied Plan in Sidebar/Plans/Projects, and auto-refreshes building -> delivered -> stale statuses while page remains open
test('PAH_UC6_1_DelegationGateLockOnboardingZeroPlaintextPATAndLiveRefresh', async ({
  page,
  context,
}) => {
  if (!env) throw new Error('test environment not initialized');
  recordDataSource(
    'PAH_UC6_1',
    'plan-agent-handoff.spec.ts::PAH_UC6_1_DelegationGateLockOnboardingZeroPlaintextPATAndLiveRefresh',
    'Playwright Chromium against real Go cmd/server + PostgreSQL 16 + React Vite SPA (with page.route simulating external MCP building/delivered status transitions and real backend Plan Reopen for stale)',
  );

  await context.grantPermissions(['clipboard-read', 'clipboard-write']);

  const consoleErrors: string[] = [];
  const pageErrors: string[] = [];
  page.on('console', (msg) => {
    if (msg.type() === 'error') consoleErrors.push(msg.text());
  });
  page.on('pageerror', (err) => pageErrors.push(err.message));

  // 1. Seller creates, clarifies, and applies a Plan (opens pending high-risk Gates)
  await loginAs(page, 'eason.seller@example.com', 'Eason (Seller)');
  const planId = await createAndClarifyPlanToReady(
    page,
    'Plan Agent Handoff E2E\nVerify delegation gate lock, onboarding jump, zero plaintext PAT, and live status polling.',
  );

  await expect(page.getByTestId('s2-apply-plan-btn')).toBeEnabled({ timeout: 10_000 });
  await page.getByTestId('s2-apply-plan-btn').click();
  await expect(page.getByTestId('s2-plan-status')).toHaveAttribute('data-status', 'applied', {
    timeout: 15_000,
  });

  // Pending gates must exist and lock delegation with "待簽核完成後可委派"
  await expect(page.locator('[data-testid^="inline-gate-card-"]').first()).toBeVisible({
    timeout: 10_000,
  });
  await expect(page.getByTestId('s2-delegation-reasons')).toContainText('待簽核完成後可委派', {
    timeout: 10_000,
  });
  await expect(page.getByTestId('s2-create-delegation-btn')).toHaveCount(0);

  // Auditor must NOT see the delegation card at all
  await page.getByTestId('logout-btn').click();
  await loginAs(page, 'audit.viewer@example.com', 'Riley (Auditor)');
  await page.getByTestId(`s2-sidebar-plan-${planId}`).click();
  await expect(page.getByTestId('s2-plan-workbench')).toBeVisible({ timeout: 10_000 });
  await expect(page.getByTestId('s2-delegation-card')).toHaveCount(0);

  // 2. BU Owner logs in, sees pending gate lock, approves all inline gates, then sees first-time onboarding guide
  await page.getByTestId('logout-btn').click();
  await loginAs(page, 'uria.buowner@example.com', 'Uria (BU Owner)');
  await page.getByTestId(`s2-sidebar-plan-${planId}`).click();
  await expect(page.getByTestId('s2-delegation-reasons')).toContainText('待簽核完成後可委派', {
    timeout: 10_000,
  });
  await expect(page.getByTestId('s2-create-delegation-btn')).toHaveCount(0);

  // Approve every pending inline gate for this plan
  while ((await page.locator('[data-testid^="inline-gate-approve-"]').count()) > 0) {
    const approveBtn = page.locator('[data-testid^="inline-gate-approve-"]').first();
    await expect(approveBtn).toBeEnabled({ timeout: 10_000 });
    const decideResPromise = page.waitForResponse(
      (res) => res.url().includes('/gates/') && res.request().method() === 'POST',
    );
    await approveBtn.click();
    const decideRes = await decideResPromise;
    expect(decideRes.status()).toBe(200);
    await page.waitForTimeout(150);
  }

  // Once gates pass, Uria has no Agent Profile & no PAT -> must see onboarding prompt + setup button, NO delegate button
  await expect(page.getByTestId('s2-delegation-onboarding')).toBeVisible({ timeout: 10_000 });
  await expect(page.getByTestId('s2-delegation-setup-btn')).toBeVisible();
  await expect(page.getByTestId('s2-create-delegation-btn')).toHaveCount(0);

  // 3. Click setup button to jump directly to 個人 Agent 銜接, save profile & issue PAT
  await page.getByTestId('s2-delegation-setup-btn').click();
  await expect(page.getByTestId('agent-type-select')).toBeVisible({ timeout: 10_000 });

  await page.getByTestId('agent-type-select').selectOption('claude_code');
  const saveProfilePromise = page.waitForResponse(
    (res) => res.url().endsWith('/api/v1/me/agent-profile') && res.request().method() === 'PUT',
  );
  await page.getByTestId('save-agent-profile-btn').click();
  const saveProfileRes = await saveProfilePromise;
  expect(saveProfileRes.status()).toBe(200);

  await page.getByTestId('pat-name-input').fill('uria-pah-e2e-agent');
  await page.getByTestId('pat-scope-mcp-read').check();
  await page.getByTestId('pat-scope-mcp-write').check();
  const issuePatPromise = page.waitForResponse(
    (res) => res.url().endsWith('/api/v1/me/tokens') && res.request().method() === 'POST',
  );
  await page.getByTestId('issue-pat-btn').click();
  const issuePatRes = await issuePatPromise;
  expect(issuePatRes.status()).toBe(201);
  await expect(page.getByTestId('pat-plaintext-banner')).toBeVisible({ timeout: 10_000 });
  // Close one-time PAT banner before returning to PlanWorkbench
  await page.getByTestId('pat-plaintext-close-btn').click();

  // 4. Return to Plan via Sidebar (note: applied Plan with pending_gates=0 is still accessible in Plans/Sidebar;
  // before delegation is created, navigate via Plans list)
  await page.getByTestId('s2-nav-plans').click();
  await expect(page.getByTestId(`s2-open-plan-${planId}`)).toBeVisible({ timeout: 10_000 });
  await page.getByTestId(`s2-open-plan-${planId}`).click();

  // Now eligible! Onboarding disappears and "委派給個人 Coding Agent" button appears
  await expect(page.getByTestId('s2-delegation-onboarding')).toHaveCount(0, { timeout: 10_000 });
  await expect(page.getByTestId('s2-create-delegation-btn')).toBeVisible({ timeout: 10_000 });
  await expect(page.getByTestId('s2-create-delegation-btn')).toContainText('委派給個人 Coding Agent');

  const createDelPromise = page.waitForResponse(
    (res) =>
      res.url().endsWith(`/api/v1/business-units/bu-alpha/plans/${planId}/delegations`) &&
      res.request().method() === 'POST',
  );
  await page.getByTestId('s2-create-delegation-btn').click();
  const createDelRes = await createDelPromise;
  expect(createDelRes.status()).toBe(201);

  // Verify delegation status, snippet, copy command button, and ZERO plaintext pat_ anywhere on page
  await expect(page.getByTestId('s2-delegation-status')).toHaveText('已委派', {
    timeout: 10_000,
  });
  await expect(page.getByTestId('s2-delegation-config-snippet')).toBeVisible();
  await expect(page.getByTestId('s2-delegation-config-snippet')).toContainText('SDLC_AGENT_PAT');
  await expect(page.getByTestId('s2-delegation-command-template')).toBeVisible();

  await page.getByTestId('s2-copy-delegation-cmd').click();
  await expect(page.getByTestId('s2-copy-delegation-cmd')).toContainText('已複製啟動指令');
  const copiedText = await page.evaluate(() => navigator.clipboard.readText());
  expect(copiedText.length).toBeGreaterThan(0);
  expect(copiedText).not.toContain('pat_');

  const fullBodyText = await page.evaluate(() => document.body.innerText);
  expect(fullBodyText).not.toContain('pat_');

  // 5. Verify applied & delegated Plan is retained in Sidebar, PlansListView, and Projects BuOverviewCards
  await expect(page.getByTestId(`s2-sidebar-plan-${planId}`)).toBeVisible({ timeout: 10_000 });
  await expect(page.getByTestId(`s2-sidebar-plan-status-${planId}`)).toHaveText('已委派');

  await page.getByTestId('s2-nav-plans').click();
  await expect(page.getByTestId(`plan-delegation-status-${planId}`)).toHaveText('已委派', {
    timeout: 10_000,
  });

  const projectsOverviewPromise = page.waitForResponse(
    (res) =>
      res.url().endsWith('/api/v1/business-units/bu-alpha/workspace/overview') &&
      res.request().method() === 'GET',
  );
  await page.getByTestId('s2-nav-projects').click();
  await projectsOverviewPromise;
  await expect(page.getByTestId('bu-card-delegations-bu-alpha')).toContainText('已委派 1', {
    timeout: 10_000,
  });

  // 6. Simulate external MCP progression (building 1/2 -> delivered 2/2) while page stays open
  //    and verify window focus / visibilitychange auto-refresh updates Projects card + Sidebar
  let simulatedStage: 'building' | 'delivered' = 'building';
  await page.route('**/api/v1/business-units/bu-alpha/workspace/overview', async (route) => {
    const response = await route.fetch();
    const json = (await response.json()) as {
      plans_summary: {
        items: Array<{
          plan_id: string;
          delegation_status: string;
          delegation_completed_nodes: number;
          delegation_total_nodes: number;
        }>;
      };
    };
    for (const item of json.plans_summary.items) {
      if (item.plan_id === planId) {
        item.delegation_status = simulatedStage;
        item.delegation_total_nodes = 2;
        item.delegation_completed_nodes = simulatedStage === 'building' ? 1 : 2;
      }
    }
    await route.fulfill({
      status: response.status(),
      headers: { ...response.headers(), 'content-type': 'application/json' },
      body: JSON.stringify(json),
    });
  });

  await page.evaluate(() => window.dispatchEvent(new Event('focus')));
  await expect(page.getByTestId(`s2-sidebar-plan-status-${planId}`)).toHaveText(
    'Agent 實作中 1/2',
    { timeout: 10_000 },
  );
  await expect(page.getByTestId('bu-card-delegations-bu-alpha')).toContainText('Agent 實作中 1', {
    timeout: 10_000,
  });

  simulatedStage = 'delivered';
  await page.evaluate(() => {
    document.dispatchEvent(new Event('visibilitychange'));
  });
  await expect(page.getByTestId(`s2-sidebar-plan-status-${planId}`)).toHaveText('已交付', {
    timeout: 10_000,
  });
  await expect(page.getByTestId('bu-card-delegations-bu-alpha')).toContainText('已交付 1', {
    timeout: 10_000,
  });

  // Simulate sync_degraded flag from read-time reconciliation failure on overview & delegations
  await page.route('**/api/v1/business-units/bu-alpha/workspace/overview', async (route) => {
    const response = await route.fetch();
    const json = (await response.json()) as {
      plans_summary: {
        items: Array<{
          plan_id: string;
          delegation_status: string;
          delegation_sync_degraded: boolean;
        }>;
      };
    };
    for (const item of json.plans_summary.items) {
      if (item.plan_id === planId) {
        item.delegation_status = 'building';
        item.delegation_sync_degraded = true;
      }
    }
    await route.fulfill({
      status: response.status(),
      headers: { ...response.headers(), 'content-type': 'application/json' },
      body: JSON.stringify(json),
    });
  });

  await page.getByTestId('s2-nav-plans').click();
  await expect(page.getByTestId(`plan-delegation-degraded-${planId}`)).toHaveText('同步異常', {
    timeout: 10_000,
  });

  await page.unroute('**/api/v1/business-units/bu-alpha/workspace/overview');

  // 7. Real backend Plan Reopen -> marks non-terminal delegation as stale ("已過期")
  const sellerToken = await devLoginApi(env.apiBaseUrl, 'eason.seller@example.com');
  const planRes = await fetch(
    `${env.apiBaseUrl}/api/v1/business-units/bu-alpha/plans/${encodeURIComponent(planId)}`,
    { headers: { Authorization: `Bearer ${sellerToken}` } },
  );
  expect(planRes.status).toBe(200);
  const planJson = (await planRes.json()) as {
    etag: string;
    questions: Array<{ id: string; required: boolean; status: string; options: Array<{ id: string }> }>;
  };
  const optionalPendingQ = planJson.questions.find((q) => !q.required && q.status === 'pending');
  expect(optionalPendingQ).toBeDefined();

  const reopenRes = await fetch(
    `${env.apiBaseUrl}/api/v1/business-units/bu-alpha/plans/${encodeURIComponent(planId)}/answers`,
    {
      method: 'POST',
      headers: {
        'Content-Type': 'application/json',
        Authorization: `Bearer ${sellerToken}`,
        'If-Match': planJson.etag,
        'Idempotency-Key': crypto.randomUUID(),
      },
      body: JSON.stringify({
        question_id: optionalPendingQ!.id,
        selected_options: [optionalPendingQ!.options[0].id],
        answered_role: 'seller',
      }),
    },
  );
  expect(reopenRes.status).toBe(200);

  // Switch to Plans & back to Projects (or open PlanWorkbench) -> shows 已過期 from real DB!
  await page.getByTestId('s2-nav-plans').click();
  await expect(page.getByTestId(`plan-delegation-status-${planId}`)).toHaveText('已過期', {
    timeout: 10_000,
  });
  await expect(page.getByTestId(`s2-sidebar-plan-status-${planId}`)).toContainText('已過期');

  await page.getByTestId(`s2-open-plan-${planId}`).click();
  await expect(page.getByTestId('s2-delegation-status')).toHaveText('已過期', {
    timeout: 10_000,
  });
  await expect(page.getByTestId('s2-create-delegation-btn')).toHaveCount(0);

  expect(consoleErrors).toEqual([]);
  expect(pageErrors).toEqual([]);
});

// @bdd-scenario:PAH_UC6_1
// AC-ASSERT: PAH_UC6_1 15s polling interval auto-refreshes delegation status without page navigation or focus/visibilitychange events, and clears buCardsLoading when silent refresh cancels an in-flight loadAllBuOverviews request
test('PAH_UC6_1_PollingIntervalAutoRefreshAndClearsCancelledOverviewLoading', async ({
  page,
}) => {
  if (!env) throw new Error('test environment not initialized');
  recordDataSource(
    'PAH_UC6_1',
    'plan-agent-handoff.spec.ts::PAH_UC6_1_PollingIntervalAutoRefreshAndClearsCancelledOverviewLoading',
    'Playwright clock-controlled 15s interval polling against real Go cmd/server + React SPA with route-level overview status progression and in-flight loadAllBuOverviews cancellation',
  );

  const consoleErrors: string[] = [];
  const pageErrors: string[] = [];
  page.on('console', (msg) => {
    if (msg.type() === 'error') consoleErrors.push(msg.text());
  });
  page.on('pageerror', (err) => pageErrors.push(err.message));

  await page.clock.install();

  let currentStatus: 'delegated' | 'building' | 'delivered' = 'delegated';
  let overviewRequestCount = 0;
  let holdSecondOverviewPhase: 'off' | 'skip-first' | 'hold-next' = 'off';
  let releaseHeldOverview: (() => void) | null = null;

  await page.route('**/api/v1/business-units/bu-alpha/workspace/overview', async (route) => {
    overviewRequestCount += 1;
    const response = await route.fetch();
    const json = (await response.json()) as {
      plans_summary: {
        items: Array<{
          plan_id: string;
          title: string;
          status: string;
          total_questions: number;
          answered_required: number;
          open_gates: number;
          delegation_status: string;
          delegation_completed_nodes: number;
          delegation_total_nodes: number;
          delegation_sync_degraded: boolean;
          updated_at: string;
        }>;
      };
    };

    if (holdSecondOverviewPhase === 'skip-first') {
      holdSecondOverviewPhase = 'hold-next';
    } else if (holdSecondOverviewPhase === 'hold-next') {
      holdSecondOverviewPhase = 'off';
      await new Promise<void>((resolve) => {
        releaseHeldOverview = resolve;
      });
    }

    const injectedItem = {
      plan_id: 'plan-polling-e2e',
      title: 'Polling Interval Verification Plan',
      status: 'applied',
      total_questions: 3,
      answered_required: 3,
      open_gates: 0,
      delegation_status: currentStatus,
      delegation_completed_nodes:
        currentStatus === 'delivered' ? 2 : currentStatus === 'building' ? 1 : 0,
      delegation_total_nodes: 2,
      delegation_sync_degraded: false,
      updated_at: new Date().toISOString(),
    };
    const existingIdx = json.plans_summary.items.findIndex(
      (i) => i.plan_id === injectedItem.plan_id,
    );
    if (existingIdx >= 0) {
      json.plans_summary.items[existingIdx] = injectedItem;
    } else {
      json.plans_summary.items.push(injectedItem);
    }

    try {
      await route.fulfill({
        status: response.status(),
        headers: { ...response.headers(), 'content-type': 'application/json' },
        body: JSON.stringify(json),
      });
    } catch {
      // Request was aborted by silentRefreshDelegations before fulfillment
    }
  });

  await loginAs(page, 'uria.buowner@example.com', 'Uria (BU Owner)');
  await expect(page.getByTestId('bu-card-delegations-bu-alpha')).toContainText('已委派 1', {
    timeout: 10_000,
  });
  await expect(page.getByText('正在同步各事業部狀態...')).toHaveCount(0, { timeout: 10_000 });

  // 1. Advance virtual clock past 15s WITHOUT changing views or firing focus/visibilitychange
  currentStatus = 'building';
  const countBeforePoll = overviewRequestCount;
  const pollResPromise = page.waitForResponse(
    (res) =>
      res.url().endsWith('/api/v1/business-units/bu-alpha/workspace/overview') &&
      res.request().method() === 'GET' &&
      overviewRequestCount > countBeforePoll,
  );
  await page.clock.fastForward(16_000);
  await pollResPromise;
  expect(overviewRequestCount).toBeGreaterThan(countBeforePoll);
  await expect(page.getByTestId('bu-card-delegations-bu-alpha')).toContainText('Agent 實作中 1', {
    timeout: 10_000,
  });

  // 2. Trigger loadAllBuOverviews via same-view Projects click, hold its overview request,
  //    then fire 15s silent refresh to cancel it and verify "正在同步各事業部狀態..." clears
  holdSecondOverviewPhase = 'skip-first';
  await page.getByTestId('s2-nav-projects').click();
  await expect(page.getByText('正在同步各事業部狀態...')).toBeVisible({ timeout: 10_000 });

  currentStatus = 'delivered';
  const countBeforeCancelPoll = overviewRequestCount;
  const cancelPollResPromise = page.waitForResponse(
    (res) =>
      res.url().endsWith('/api/v1/business-units/bu-alpha/workspace/overview') &&
      res.request().method() === 'GET' &&
      overviewRequestCount > countBeforeCancelPoll,
  );
  await page.clock.fastForward(16_000);
  await cancelPollResPromise;

  await expect(page.getByText('正在同步各事業部狀態...')).toHaveCount(0, { timeout: 10_000 });
  await expect(page.getByTestId('bu-card-delegations-bu-alpha')).toContainText('已交付 1', {
    timeout: 10_000,
  });

  if (releaseHeldOverview) {
    (releaseHeldOverview as () => void)();
    releaseHeldOverview = null;
  }
  await page.unroute('**/api/v1/business-units/bu-alpha/workspace/overview');

  expect(consoleErrors).toEqual([]);
  expect(pageErrors).toEqual([]);
});
