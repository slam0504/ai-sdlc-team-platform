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

async function createPlanViaUI(page: Page, promptText: string): Promise<string> {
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
  await expect(page.getByTestId(`s2-question-card-${createdPlan.plan_id}-q-biz-1`)).toBeVisible({
    timeout: 10_000,
  });
  return createdPlan.plan_id;
}

test.beforeAll(async () => {
  env = await startTestEnvironment({
    schemaPrefix: 'pwtc_e2e',
    binaryPrefix: 'pwtc-api-server',
    seeds: [
      {
        buId: 'bu-alpha',
        title: 'ALPHA-PWTC-SEED-101',
        summary: 'Alpha baseline promise for two-column PlanWorkbench E2E',
        visibilityGroup: 'grp-alpha-core',
        rules: ['Baseline SLA 99.95%'],
        cornerCases: ['Two-column layout & layer progress placement'],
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

// @bdd-scenario PWTC_S01_1
// AC-ASSERT: PWTC_S01_1 Desktop viewport (>= 1280px) renders .s2-workbench-grid with exactly 2 direct side-by-side columns (clarify left, spec right), zero plan-idea-notes / plan-ai-progress nodes inside s2-plan-workbench, and zero console/page errors
test('PWTC_S01_1_TwoColumnLayoutRemovesNotesAndAIProgress', async ({ page }) => {
  if (!env) throw new Error('test environment not initialized');
  recordDataSource(
    'PWTC_S01_1',
    'plan-workbench-two-column.spec.ts::PWTC_S01_1_TwoColumnLayoutRemovesNotesAndAIProgress',
    'Playwright Chromium against real Go cmd/server + PostgreSQL 16 + React Vite SPA',
  );

  const consoleErrors: string[] = [];
  const pageErrors: string[] = [];
  page.on('console', (msg) => {
    if (msg.type() === 'error') consoleErrors.push(msg.text());
  });
  page.on('pageerror', (err) => pageErrors.push(err.message));

  await page.setViewportSize({ width: 1280, height: 900 });
  await loginAs(page, 'eason.seller@example.com', 'Eason (Seller)');
  const planId = await createPlanViaUI(
    page,
    'Two-Column Plan Workbench Layout\nVerify 2-column layout and removal of notes & AI progress.',
  );

  const workbench = page.getByTestId('s2-plan-workbench');
  await expect(workbench).toBeVisible();

  await expect(workbench.getByTestId('plan-idea-notes')).toHaveCount(0);
  await expect(workbench.getByTestId('plan-ai-progress')).toHaveCount(0);

  const grid = workbench.locator('.s2-workbench-grid');
  await expect(grid).toBeVisible();
  const directCols = grid.locator(':scope > *');
  await expect(directCols).toHaveCount(2);

  const leftCol = directCols.nth(0);
  const rightCol = directCols.nth(1);
  await expect(leftCol).toContainText('釐清問卷');
  await expect(leftCol.getByTestId(`s2-question-card-${planId}-q-biz-1`)).toBeVisible();
  await expect(rightCol.getByTestId('s2-impact-mindmap')).toBeVisible();
  await expect(rightCol.getByTestId('s2-plan-inline-gates')).toBeVisible();

  const leftBox = await leftCol.boundingBox();
  const rightBox = await rightCol.boundingBox();
  expect(leftBox).not.toBeNull();
  expect(rightBox).not.toBeNull();
  expect(rightBox!.x).toBeGreaterThan(leftBox!.x);
  expect(rightBox!.x).toBeGreaterThanOrEqual(leftBox!.x + leftBox!.width - 1);

  expect(consoleErrors).toEqual([]);
  expect(pageErrors).toEqual([]);
});

// @bdd-scenario PWTC_S01_2
// AC-ASSERT: PWTC_S01_2 s2-plan-layers sits inside the right column below s2-plan-inline-gates with s2-answered-history absent before answering, and after submitting the required business question s2-plan-layers advances to product while s2-answered-history appears below s2-plan-layers showing the submitted answer with zero console/page errors
test('PWTC_S01_2_LayerProgressAndAnsweredHistoryMoveBelowRightColumn', async ({ page }) => {
  if (!env) throw new Error('test environment not initialized');
  recordDataSource(
    'PWTC_S01_2',
    'plan-workbench-two-column.spec.ts::PWTC_S01_2_LayerProgressAndAnsweredHistoryMoveBelowRightColumn',
    'Playwright Chromium against real Go cmd/server + PostgreSQL 16 + React Vite SPA',
  );

  const consoleErrors: string[] = [];
  const pageErrors: string[] = [];
  page.on('console', (msg) => {
    if (msg.type() === 'error') consoleErrors.push(msg.text());
  });
  page.on('pageerror', (err) => pageErrors.push(err.message));

  await page.setViewportSize({ width: 1280, height: 900 });
  await loginAs(page, 'eason.seller@example.com', 'Eason (Seller)');
  const planId = await createPlanViaUI(
    page,
    'Two-Column Progress & History Placement\nVerify layer progress and answered history move to bottom of right column.',
  );

  const workbench = page.getByTestId('s2-plan-workbench');
  const directCols = workbench.locator('.s2-workbench-grid > *');
  const rightCol = directCols.last();

  await expect(rightCol.getByTestId('s2-plan-inline-gates')).toBeVisible({ timeout: 10_000 });
  await expect(rightCol.getByTestId('s2-plan-layers')).toBeVisible({ timeout: 10_000 });
  await expect(workbench.getByTestId('s2-answered-history')).toHaveCount(0);

  const gatesBox = await rightCol.getByTestId('s2-plan-inline-gates').boundingBox();
  const layersBoxBefore = await rightCol.getByTestId('s2-plan-layers').boundingBox();
  expect(gatesBox).not.toBeNull();
  expect(layersBoxBefore).not.toBeNull();
  expect(layersBoxBefore!.y).toBeGreaterThanOrEqual(gatesBox!.y + gatesBox!.height - 1);

  const otherAnswerText = 'Enterprise SAML SLA alignment';
  await page.getByTestId(`s2-q-opt-${planId}-q-biz-1-ent`).check();
  await page.getByTestId(`s2-q-other-${planId}-q-biz-1`).fill(otherAnswerText);
  const answerResPromise = page.waitForResponse(
    (res) =>
      res.url().endsWith(`/api/v1/business-units/bu-alpha/plans/${planId}/answers`) &&
      res.request().method() === 'POST',
  );
  await page.getByTestId(`s2-q-submit-${planId}-q-biz-1`).click();
  const answerRes = await answerResPromise;
  expect(answerRes.status()).toBe(200);

  const layersInRight = rightCol.getByTestId('s2-plan-layers');
  await expect(layersInRight.locator('[data-layer="business"]')).toHaveClass(/done/, {
    timeout: 10_000,
  });
  await expect(layersInRight.locator('[data-layer="product"]')).toHaveClass(/active/, {
    timeout: 10_000,
  });

  const historyInRight = rightCol.getByTestId('s2-answered-history');
  await expect(historyInRight).toBeVisible({ timeout: 10_000 });
  await expect(historyInRight).toContainText(otherAnswerText);

  const layersBoxAfter = await layersInRight.boundingBox();
  const historyBox = await historyInRight.boundingBox();
  expect(layersBoxAfter).not.toBeNull();
  expect(historyBox).not.toBeNull();
  expect(historyBox!.y).toBeGreaterThanOrEqual(layersBoxAfter!.y + layersBoxAfter!.height - 1);

  expect(consoleErrors).toEqual([]);
  expect(pageErrors).toEqual([]);
});
