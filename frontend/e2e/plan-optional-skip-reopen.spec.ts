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

test.beforeAll(async () => {
  env = await startTestEnvironment({
    schemaPrefix: 'posr_e2e',
    binaryPrefix: 'posr-api-server',
    seeds: [
      {
        buId: 'bu-alpha',
        title: 'ALPHA-POSR-SEED-101',
        summary: 'Alpha baseline promise for optional skip & reopen E2E',
        visibilityGroup: 'grp-alpha-core',
        rules: ['Baseline SLA 99.95%'],
        cornerCases: ['Optional question skip & reopen flow'],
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

// @bdd-scenario POSR_S05_1
// AC-ASSERT: POSR_S05_1 Workbench verifies optional question skip renders locked s2-question-skipped-* card, completing three required tiers enters ready, answering optional technical question in ready/applied returns 200 without PLAN_NOT_CLARIFYING and reopens to clarifying, and clicking s2-advance-layer-btn manually advances back to ready
test('POSR_S05_1_WorkbenchOptionalSkipLockReadyAppliedReopenAndManualAdvance', async ({ page }) => {
  if (!env) throw new Error('test environment not initialized');
  recordDataSource(
    'POSR_S05_1',
    'plan-optional-skip-reopen.spec.ts::POSR_S05_1_WorkbenchOptionalSkipLockReadyAppliedReopenAndManualAdvance',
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
  await expect(page.getByTestId('s2-plan-prompt-input')).toBeVisible({ timeout: 10_000 });
  await page
    .getByTestId('s2-plan-prompt-input')
    .fill('Optional Skip & Reopen Plan\nVerify skipping optional question and reopening from ready/applied.');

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

  // 1. Business layer: required q-biz-1 has NO skip button; optional q-biz-2 HAS skip button.
  const bizReqCard = page.getByTestId(`s2-question-card-${planId}-q-biz-1`);
  const bizOptCard = page.getByTestId(`s2-question-card-${planId}-q-biz-2`);
  await expect(bizReqCard).toBeVisible({ timeout: 10_000 });
  await expect(bizOptCard).toBeVisible({ timeout: 10_000 });
  await expect(page.getByTestId(`s2-q-skip-${planId}-q-biz-1`)).toHaveCount(0);
  await expect(page.getByTestId(`s2-q-skip-${planId}-q-biz-2`)).toBeVisible();

  const skipResPromise = page.waitForResponse(
    (res) =>
      res.url().endsWith(`/api/v1/business-units/bu-alpha/plans/${planId}/questions/${planId}-q-biz-2/skip`) &&
      res.request().method() === 'POST',
  );
  await page.getByTestId(`s2-q-skip-${planId}-q-biz-2`).click();
  const skipRes = await skipResPromise;
  expect(skipRes.status()).toBe(200);

  // Skipped question switches to locked s2-question-skipped-* card and Plan stays clarifying/business.
  await expect(page.getByTestId(`s2-question-skipped-${planId}-q-biz-2`)).toBeVisible({
    timeout: 10_000,
  });
  await expect(page.getByTestId(`s2-question-skipped-${planId}-q-biz-2`)).toContainText(
    '已略過並鎖定',
  );
  await expect(page.getByTestId(`s2-question-card-${planId}-q-biz-2`)).toHaveCount(0);
  await expect(page.getByTestId('s2-plan-status')).toHaveAttribute('data-status', 'clarifying');
  await expect(
    page.locator('[data-testid="s2-plan-layers"] [data-layer="business"]'),
  ).toHaveClass(/active/);

  // 2. Complete required questions across business -> product -> technical to enter ready.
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

  // 3. In ready status, answer pending optional technical question q-tech-2:
  //    must return 200 OK (no PLAN_NOT_CLARIFYING), reopen to clarifying/technical, and show s2-advance-layer-btn.
  const techOptCard = page.getByTestId(`s2-question-card-${planId}-q-tech-2`);
  await expect(techOptCard).toBeVisible({ timeout: 10_000 });
  await expect(techOptCard).toContainText('補答此選答題會將計畫退回至對應階段並重算規格草案');

  await page.getByTestId(`s2-q-opt-${planId}-q-tech-2-contract_test`).check();
  const readyReopenResPromise = page.waitForResponse(
    (res) =>
      res.url().endsWith(`/api/v1/business-units/bu-alpha/plans/${planId}/answers`) &&
      res.request().method() === 'POST',
  );
  await page.getByTestId(`s2-q-submit-${planId}-q-tech-2`).click();
  const readyReopenRes = await readyReopenResPromise;
  expect(readyReopenRes.status()).toBe(200);
  const readyReopenBody = await readyReopenRes.text();
  expect(readyReopenBody).not.toContain('PLAN_NOT_CLARIFYING');

  await expect(page.getByTestId('s2-plan-status')).toHaveAttribute('data-status', 'clarifying', {
    timeout: 10_000,
  });
  await expect(
    page.locator('[data-testid="s2-plan-layers"] [data-layer="technical"]'),
  ).toHaveClass(/active/);
  await expect(page.getByTestId('s2-apply-result')).toContainText('退回至「技術規格與實作 (Technical)」');

  // 4. Click s2-advance-layer-btn to manually advance back to ready.
  const advBtn = page.getByTestId('s2-advance-layer-btn');
  await expect(advBtn).toBeVisible({ timeout: 10_000 });
  await expect(advBtn).toBeEnabled();
  const advReadyPromise = page.waitForResponse(
    (res) =>
      res.url().endsWith(`/api/v1/business-units/bu-alpha/plans/${planId}/advance-layer`) &&
      res.request().method() === 'POST',
  );
  await advBtn.click();
  const advReadyRes = await advReadyPromise;
  expect(advReadyRes.status()).toBe(200);

  await expect(page.getByTestId('s2-plan-status')).toHaveAttribute('data-status', 'ready', {
    timeout: 10_000,
  });
  await expect(page.getByTestId('s2-apply-plan-btn')).toBeEnabled({ timeout: 10_000 });

  // 5. Apply Plan -> applied, then answer optional product question q-prod-2 in applied status,
  //    verify reopen to clarifying/product, manually advance product -> technical -> ready, and reapply.
  await page.getByTestId('s2-apply-plan-btn').click();
  await expect(page.getByTestId('s2-plan-status')).toHaveAttribute('data-status', 'applied', {
    timeout: 15_000,
  });

  const prodOptCard = page.getByTestId(`s2-question-card-${planId}-q-prod-2`);
  await expect(prodOptCard).toBeVisible({ timeout: 10_000 });
  await page.getByTestId(`s2-q-opt-${planId}-q-prod-2-keep_tier`).check();
  const appliedReopenPromise = page.waitForResponse(
    (res) =>
      res.url().endsWith(`/api/v1/business-units/bu-alpha/plans/${planId}/answers`) &&
      res.request().method() === 'POST',
  );
  await page.getByTestId(`s2-q-submit-${planId}-q-prod-2`).click();
  const appliedReopenRes = await appliedReopenPromise;
  expect(appliedReopenRes.status()).toBe(200);
  expect(await appliedReopenRes.text()).not.toContain('PLAN_NOT_CLARIFYING');

  await expect(page.getByTestId('s2-plan-status')).toHaveAttribute('data-status', 'clarifying', {
    timeout: 10_000,
  });
  await expect(
    page.locator('[data-testid="s2-plan-layers"] [data-layer="product"]'),
  ).toHaveClass(/active/);

  // Advance product -> technical, then technical -> ready.
  await page.getByTestId('s2-advance-layer-btn').click();
  await expect(
    page.locator('[data-testid="s2-plan-layers"] [data-layer="technical"]'),
  ).toHaveClass(/active/, { timeout: 10_000 });

  await page.getByTestId('s2-advance-layer-btn').click();
  await expect(page.getByTestId('s2-plan-status')).toHaveAttribute('data-status', 'ready', {
    timeout: 10_000,
  });

  // Reapply succeeds and skipped business question remains locked throughout.
  await page.getByTestId('s2-apply-plan-btn').click();
  await expect(page.getByTestId('s2-plan-status')).toHaveAttribute('data-status', 'applied', {
    timeout: 15_000,
  });
  await expect(page.getByTestId(`s2-question-skipped-${planId}-q-biz-2`)).toBeVisible();

  expect(consoleErrors).toEqual([]);
  expect(pageErrors).toEqual([]);
});
