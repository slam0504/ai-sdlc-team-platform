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

async function loginAs(page: Page, email: string, expectedUserId: string) {
  await expect(page.getByTestId('login-email-input')).toBeVisible({ timeout: 10_000 });
  await page.getByTestId('login-email-input').fill(email);
  await page.getByTestId('login-submit-btn').click();
  await expect(page.getByTestId('current-user-info')).toContainText(expectedUserId, {
    timeout: 10_000,
  });
}

async function seedStaleAlphaNode(apiBaseUrl: string) {
  const login = async (email: string): Promise<string> => {
    const r = await fetch(`${apiBaseUrl}/api/v1/auth/dev-login`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ email }),
    });
    if (r.status !== 200) throw new Error(`dev-login ${email} failed: ${r.status}`);
    return ((await r.json()) as { access_token: string }).access_token;
  };
  const sellerToken = await login('eason.seller@example.com');
  const opsToken = await login('ops.release@example.com');

  const createRes = await fetch(`${apiBaseUrl}/api/v1/business-units/bu-alpha/decision-nodes`, {
    method: 'POST',
    headers: {
      'Content-Type': 'application/json',
      Authorization: `Bearer ${sellerToken}`,
      'If-Match': '"0"',
      'Idempotency-Key': crypto.randomUUID(),
    },
    body: JSON.stringify({
      node_type: 'goal',
      title: 'LEGACYSTALE999 Baseline',
      summary: 'Deprecated LEGACYSTALE999 Recovery Plan Renew LEGACYSTALE999 deprecated baseline',
      visibility_group: 'grp-alpha-core',
      rules: ['LEGACYSTALE999 deprecated baseline rule'],
      corner_cases: ['LEGACYSTALE999 transition case'],
    }),
  });
  if (createRes.status !== 201) {
    throw new Error(`seed stale goal create failed: ${createRes.status} ${await createRes.text()}`);
  }
  const created = (await createRes.json()) as { node_id: string; aggregate_version: number };

  const confirmRes = await fetch(
    `${apiBaseUrl}/api/v1/business-units/bu-alpha/decision-nodes/${encodeURIComponent(created.node_id)}/confirm`,
    {
      method: 'POST',
      headers: {
        'Content-Type': 'application/json',
        Authorization: `Bearer ${sellerToken}`,
        'If-Match': `"${created.aggregate_version}"`,
        'Idempotency-Key': crypto.randomUUID(),
      },
      body: JSON.stringify({
        risk_tier: 'low',
        target_lifecycle_state: 'Active',
        confirmation_note: 'Activate LEGACYSTALE999 baseline before marking stale',
      }),
    },
  );
  if (confirmRes.status !== 200) {
    throw new Error(`seed stale goal confirm failed: ${confirmRes.status} ${await confirmRes.text()}`);
  }
  const confirmed = (await confirmRes.json()) as { aggregate_version: number };

  const staleRes = await fetch(
    `${apiBaseUrl}/api/v1/business-units/bu-alpha/decision-nodes/${encodeURIComponent(created.node_id)}/low-risk-transitions`,
    {
      method: 'POST',
      headers: {
        'Content-Type': 'application/json',
        Authorization: `Bearer ${opsToken}`,
        'If-Match': `"${confirmed.aggregate_version}"`,
        'Idempotency-Key': crypto.randomUUID(),
      },
      body: JSON.stringify({
        decision_action: 'mark_stale',
        from_lifecycle_state: 'Active',
        target_lifecycle_state: 'Stale',
        risk_tier: 'low',
        actor_role: 'operations',
        reason: 'LEGACYSTALE999 superseded by Stage 2 architecture',
      }),
    },
  );
  if (staleRes.status !== 200) {
    throw new Error(`seed stale goal transition failed: ${staleRes.status} ${await staleRes.text()}`);
  }
}

test.beforeAll(async () => {
  env = await startTestEnvironment({
    schemaPrefix: 's2_m7_e2e',
    binaryPrefix: 's2-e2e-api-server',
    seeds: [
      {
        buId: 'bu-alpha',
        title: 'ALPHA-S2-SEED-101',
        summary: 'Alpha baseline enterprise SLA promise for Stage 2 E2E',
        visibilityGroup: 'grp-alpha-core',
        rules: ['Alpha enterprise SSO availability 99.95%'],
        cornerCases: ['Burst SAML metadata validation'],
      },
      {
        buId: 'bu-beta',
        title: 'BETA-S2-SECRET-888',
        summary: 'Confidential Beta roadmap secret that must never leak to Alpha',
        visibilityGroup: 'grp-beta-core',
        rules: ['Beta confidential isolation rule'],
        cornerCases: ['Beta sandbox reset edge case'],
      },
    ],
  });
  await seedStaleAlphaNode(env.apiBaseUrl);
  baseUrl = env.baseUrl;
});

test.afterAll(async () => {
  if (env) {
    await env.stop();
    env = null;
  }
});

// @bdd-scenario S2_S05_1
// AC-ASSERT: S2_S05_1 Real Chromium E2E verifies AllWill dark workspace shell, Seller/Builder/Operations stats with Map/List toggle, Ops feedback one-click plan, 3-tier multi-select+Other cross-role interview, SVG Mindmap rendering New/Stale/Unchanged impact preview, Inline Gate SoD self-approval block and authorized one-click Approve, Plans/To Answer/Quick Chat views, and zero console/page errors
test('S2_S05_1_AllWillWorkspaceInterviewMindmapAndInlineGate', async ({ page }) => {
  recordDataSource(
    'S2_S05_1',
    'stage2-workspace.spec.ts::S2_S05_1_AllWillWorkspaceInterviewMindmapAndInlineGate',
    'Playwright Chromium headless against real Go cmd/server + PostgreSQL 16 + React Vite SPA',
  );

  const consoleErrors: string[] = [];
  const pageErrors: string[] = [];
  page.on('console', (msg) => {
    if (msg.type() === 'error') consoleErrors.push(msg.text());
  });
  page.on('pageerror', (err) => pageErrors.push(err.message));

  // 1. Login as Seller (eason.seller@example.com) and verify AllWill dark workspace shell + left nav
  await page.goto(baseUrl, { waitUntil: 'domcontentloaded' });
  await loginAs(page, 'eason.seller@example.com', 'usr-eason-seller');

  await expect(page.getByTestId('s2-workspace-shell')).toBeVisible({ timeout: 10_000 });
  await expect(page.getByTestId('s2-nav-new-plan')).toBeVisible();
  await expect(page.getByTestId('s2-nav-projects')).toBeVisible();
  await expect(page.getByTestId('s2-nav-to-answer')).toBeVisible();
  await expect(page.getByTestId('s2-nav-quick-chat')).toBeVisible();
  await expect(page.getByTestId('s2-nav-plans')).toBeVisible();

  // Verify Stage 1 single-click nav tabs and Decision Board remain intact
  await expect(page.getByTestId('nav-board')).toBeVisible();
  await expect(page.getByTestId('nav-gates')).toBeVisible();
  await expect(page.getByTestId('nav-collab')).toBeVisible();
  await expect(page.getByTestId('nav-agent')).toBeVisible();
  await expect(page.getByTestId('nav-audit')).toBeVisible();
  await expect(page.getByTestId('node-list')).toContainText('ALPHA-S2-SEED-101', { timeout: 10_000 });

  // Verify Workspace Map displays Seller/Builder/Operations numeric stats and supports Map/List toggle
  await expect(page.getByTestId('workspace-bu-cards')).toBeVisible({ timeout: 10_000 });
  await expect(page.getByTestId('workspace-bu-card-bu-alpha')).toBeVisible();
  await expect(page.getByTestId('bu-card-seller-bu-alpha')).toContainText('2 nodes');
  await expect(page.getByTestId('bu-card-operations-bu-alpha')).toContainText('1 reports');
  await expect(page.getByTestId('s2-workspace-map')).toBeVisible({ timeout: 10_000 });
  await expect(page.getByTestId('s2-block-seller')).toContainText('Nodes 2');
  await expect(page.getByTestId('s2-block-builder')).toContainText('Nodes 0');
  await expect(page.getByTestId('s2-block-operations')).toContainText('Reports 1');
  await expect(page.getByTestId('s2-map-canvas')).toBeVisible();

  await page.getByTestId('s2-view-toggle-list').click();
  await expect(page.getByTestId('s2-map-list')).toBeVisible();
  await expect(page.getByTestId('s2-map-list')).toContainText('ALPHA-S2-SEED-101');
  await page.getByTestId('s2-view-toggle-map').click();
  await expect(page.getByTestId('s2-map-canvas')).toBeVisible();

  // 2. Operations Weekly Report panel -> one-click "Start plan from report"
  await expect(page.getByTestId('s2-ops-feedback-panel')).toBeVisible({ timeout: 10_000 });
  await expect(page.getByTestId('s2-ops-feedback-panel')).toContainText(
    'Alpha Weekly Operations Pulse (2026-W52)',
  );
  await page.getByTestId('s2-start-plan-fb-bu-alpha-001').click();

  // 3. Three-column Plan/Clarify workbench: Left Idea/Notes + AI Progress, Business -> Product -> Technical
  await expect(page.getByTestId('s2-plan-workbench')).toBeVisible({ timeout: 10_000 });
  await expect(page.getByTestId('s2-plan-layers')).toContainText('business');
  await expect(page.getByTestId('plan-idea-notes')).toBeVisible();
  await expect(page.getByTestId('plan-ai-progress')).toBeVisible();
  const customNotes = 'Enterprise SAML pre-flight customer notes';
  await page.getByTestId('plan-idea-notes-input').fill(customNotes);

  // Trigger real AI context analysis via POST /api/v1/collab/ask
  const analyzeResponsePromise = page.waitForResponse(
    (res) => res.url().includes('/api/v1/collab/ask') && res.request().method() === 'POST',
  );
  await page.getByTestId('plan-analyze-notes-btn').click();
  const analyzeResponse = await analyzeResponsePromise;
  expect(analyzeResponse.status()).toBe(200);
  const analyzePayload = JSON.parse(analyzeResponse.request().postData() || '{}') as {
    question?: string;
    bu_ids?: string[];
  };
  expect(analyzePayload.question).toBe(customNotes);
  expect(analyzePayload.bu_ids).toEqual(['bu-alpha']);
  await expect(page.getByTestId('plan-ai-analysis-result')).toBeVisible({ timeout: 10_000 });

  // Business layer answered by Seller (multi-select + Other)
  const bizQuestion = page.locator('[data-testid^="s2-question-card-"][data-layer="business"]').first();
  await expect(bizQuestion).toBeVisible({ timeout: 10_000 });
  const bizQId = (await bizQuestion.getAttribute('data-question-id')) || '';
  expect(bizQId).toContain('-q-biz-1');

  await page.getByTestId(`s2-q-opt-${bizQId}-smb`).check();
  await page.getByTestId(`s2-q-opt-${bizQId}-ent`).check();
  await page.getByTestId(`s2-q-other-${bizQId}`).fill('Enterprise SAML onboarding guarantee');
  await page.getByTestId(`s2-q-submit-${bizQId}`).click();

  await expect(page.getByTestId('s2-plan-layers')).toContainText('product', { timeout: 10_000 });
  // Idea/Notes must retain user-entered text after plan version updates on answer submit
  await expect(page.getByTestId('plan-idea-notes-input')).toHaveValue(customNotes);

  // Cross-role handoff: logout Seller -> login Operations (ops.release@example.com)
  await page.getByTestId('logout-btn').click();
  await loginAs(page, 'ops.release@example.com', 'usr-ops-release');

  // Open Plans list, verify progress and open the active plan
  await page.getByTestId('s2-nav-plans').click();
  await expect(page.getByTestId('s2-plans-list-view')).toBeVisible({ timeout: 10_000 });
  const openPlanBtn = page.locator('[data-testid^="s2-open-plan-"]').first();
  await expect(openPlanBtn).toBeVisible({ timeout: 10_000 });
  await openPlanBtn.click();

  // Product layer answered by Operations (multi-select + Other)
  await expect(page.getByTestId('s2-plan-workbench')).toBeVisible({ timeout: 10_000 });
  const prodQuestion = page.locator('[data-testid^="s2-question-card-"][data-layer="product"]').first();
  await expect(prodQuestion).toBeVisible({ timeout: 10_000 });
  const prodQId = (await prodQuestion.getAttribute('data-question-id')) || '';
  expect(prodQId).toContain('-q-prod-1');

  await page.getByTestId(`s2-q-opt-${prodQId}-canary`).check();
  await page.getByTestId(`s2-q-opt-${prodQId}-runbook`).check();
  await page.getByTestId(`s2-q-other-${prodQId}`).fill('Weekly ops SAML runbook');
  await page.getByTestId(`s2-q-submit-${prodQId}`).click();

  await expect(page.getByTestId('s2-plan-layers')).toContainText('technical', { timeout: 10_000 });

  // Cross-role handoff: logout Operations -> login Builder (dev.builder@example.com)
  await page.getByTestId('logout-btn').click();
  await loginAs(page, 'dev.builder@example.com', 'usr-alpha-builder');

  // Open To Answer, confirm pending technical question is listed, jump to plan
  await page.getByTestId('s2-nav-to-answer').click();
  await expect(page.getByTestId('s2-to-answer-view')).toBeVisible({ timeout: 10_000 });
  await expect(page.getByTestId('s2-to-answer-questions')).toContainText('technical', {
    timeout: 10_000,
  });
  await page.locator('[data-testid^="s2-open-question-plan-"]').first().click();

  // Technical layer answered by Builder (multi-select + Other)
  await expect(page.getByTestId('s2-plan-workbench')).toBeVisible({ timeout: 10_000 });
  const techQuestion = page.locator('[data-testid^="s2-question-card-"][data-layer="technical"]').first();
  await expect(techQuestion).toBeVisible({ timeout: 10_000 });
  const techQId = (await techQuestion.getAttribute('data-question-id')) || '';
  expect(techQId).toContain('-q-tech-1');

  await page.getByTestId(`s2-q-opt-${techQId}-api`).check();
  await page.getByTestId(`s2-q-opt-${techQId}-database`).check();
  await page.getByTestId(`s2-q-other-${techQId}`).fill('Idempotent SAML metadata validation');
  await page.getByTestId(`s2-q-submit-${techQId}`).click();

  await expect(page.getByTestId('s2-plan-status')).toContainText('ready', { timeout: 10_000 });

  // 4. Right-column Decisions Impact Mindmap (SVG + CSS) from real /impact-preview API
  await expect(page.getByTestId('s2-impact-mindmap')).toBeVisible({ timeout: 10_000 });
  await expect(page.getByTestId('s2-impact-svg')).toBeVisible({ timeout: 10_000 });
  await expect(page.getByTestId('s2-impact-summary-new')).toBeVisible();
  await expect(page.getByTestId('s2-impact-summary-stale')).toBeVisible();
  await expect(page.getByTestId('s2-impact-summary-unchanged')).toBeVisible();

  const newNodesCount = await page
    .locator('[data-testid^="s2-impact-node-"][data-classification="New"]')
    .count();
  expect(newNodesCount).toBeGreaterThanOrEqual(2);
  const unchangedNodesCount = await page
    .locator('[data-testid^="s2-impact-node-"][data-classification="Unchanged"]')
    .count();
  expect(unchangedNodesCount).toBeGreaterThanOrEqual(1);
  const mindmapEdgesCount = await page.locator('[data-testid^="mindmap-edge-"]').count();
  expect(mindmapEdgesCount).toBeGreaterThanOrEqual(1);

  // Switch Mindmap to List mode and back to Map mode
  await page.getByTestId('s2-impact-view-list').click();
  await expect(page.getByTestId('s2-impact-list')).toBeVisible();
  await page.getByTestId('s2-impact-view-map').click();
  await expect(page.getByTestId('s2-impact-svg')).toBeVisible();

  // 5. Switch back to Seller (authorized for low-risk confirm) to Apply Plan with verified Gate evidence
  await page.getByTestId('logout-btn').click();
  await loginAs(page, 'eason.seller@example.com', 'usr-eason-seller');

  // Intercept /impact-preview to verify Apply stays disabled while preview is loading
  let releaseImpactPreview!: () => void;
  const impactPreviewGate = new Promise<void>((resolve) => {
    releaseImpactPreview = resolve;
  });
  let impactPreviewSeenResolve!: () => void;
  const impactPreviewSeen = new Promise<void>((resolve) => {
    impactPreviewSeenResolve = resolve;
  });
  let impactPreviewDoneResolve!: () => void;
  const impactPreviewDone = new Promise<void>((resolve) => {
    impactPreviewDoneResolve = resolve;
  });

  await page.route('**/api/v1/business-units/bu-alpha/plans/*/impact-preview', async (route) => {
    const response = await route.fetch();
    const body = await response.text();
    impactPreviewSeenResolve();
    await impactPreviewGate;
    await route
      .fulfill({
        status: response.status(),
        headers: response.headers(),
        body,
      })
      .catch(() => {});
    impactPreviewDoneResolve();
  });

  await page.getByTestId('s2-nav-plans').click();
  await expect(page.getByTestId('s2-plans-list-view')).toBeVisible({ timeout: 10_000 });
  await page.locator('[data-testid^="s2-open-plan-"]').first().click();
  await impactPreviewSeen;
  await expect(page.getByTestId('s2-apply-plan-btn')).toBeVisible({ timeout: 10_000 });

  // Even when Gate1 evidence fields are filled, Apply Plan must remain disabled until preview resolves
  await page.getByTestId('evidence-spec-manifest').fill('specs/enterprise-sso-preflight-v1.yaml');
  await page.getByTestId('evidence-base-commit').fill('a1b2c3d4e5f6a1b2c3d4e5f6a1b2c3d4e5f6a1b2');
  await expect(page.getByTestId('s2-apply-plan-btn')).toBeDisabled();

  releaseImpactPreview();
  await impactPreviewDone;
  await page.unroute('**/api/v1/business-units/bu-alpha/plans/*/impact-preview');
  await expect(page.getByTestId('s2-apply-plan-btn')).toBeEnabled({ timeout: 10_000 });

  // Apply Plan must be disabled when required Gate1 evidence fields are empty
  await page.getByTestId('evidence-base-commit').fill('');
  await expect(page.getByTestId('s2-evidence-missing-notice')).toBeVisible();
  await expect(page.getByTestId('s2-apply-plan-btn')).toBeDisabled();

  await page.getByTestId('evidence-base-commit').fill('a1b2c3d4e5f6a1b2c3d4e5f6a1b2c3d4e5f6a1b2');
  await expect(page.getByTestId('s2-apply-plan-btn')).toBeEnabled();

  await page.getByTestId('s2-apply-plan-btn').click();
  await expect(page.getByTestId('s2-plan-status')).toContainText('applied', { timeout: 15_000 });

  const inlineGateCards = page.locator('[data-testid^="inline-gate-card-"]');
  await expect(inlineGateCards.first()).toBeVisible({ timeout: 10_000 });
  const firstGateCard = inlineGateCards.first();
  const firstGateId = (await firstGateCard.getAttribute('data-gate-decision-id')) || '';
  expect(firstGateId.length).toBeGreaterThan(0);

  // Ensure inline-gate-card does NOT reuse Stage 1 gate-card-${id} testid
  await expect(page.getByTestId(`gate-card-${firstGateId}`)).toHaveCount(0);
  // Author (usr-eason-seller) must see explicit SoD block reason and disabled Approve button
  await expect(page.getByTestId(`inline-gate-sod-blocked-${firstGateId}`)).toBeVisible();
  await expect(page.getByTestId(`inline-gate-approve-${firstGateId}`)).toBeDisabled();

  // Verify WorkspaceMap SVG renders actual cross-node relationship edges after plan apply
  await page.getByTestId('s2-nav-projects').click();
  await expect(page.getByTestId('s2-workspace-map-svg')).toBeVisible({ timeout: 10_000 });
  await expect(page.locator('[data-testid^="workspace-map-edge-"]').first()).toBeVisible({
    timeout: 10_000,
  });
  const wsEdgesCount = await page.locator('[data-testid^="workspace-map-edge-"]').count();
  expect(wsEdgesCount).toBeGreaterThanOrEqual(1);

  // Verify Mindmap renders Stale classification + SVG impact edges from real Stale backend node
  await page.getByTestId('s2-nav-new-plan').click();
  await page.getByTestId('s2-plan-title-input').fill('LEGACYSTALE999 Recovery Plan');
  await page.getByTestId('s2-plan-goal-input').fill('Renew LEGACYSTALE999 deprecated baseline');
  await page.getByTestId('s2-create-plan-btn').click();
  await expect(page.getByTestId('s2-impact-svg')).toBeVisible({ timeout: 10_000 });
  await expect(
    page.locator('[data-testid^="s2-impact-node-"][data-classification="Stale"]').first(),
  ).toBeVisible({ timeout: 10_000 });
  const staleNodesCount = await page
    .locator('[data-testid^="s2-impact-node-"][data-classification="Stale"]')
    .count();
  expect(staleNodesCount).toBeGreaterThanOrEqual(1);
  const stalePlanEdgesCount = await page.locator('[data-testid^="mindmap-edge-"]').count();
  expect(stalePlanEdgesCount).toBeGreaterThanOrEqual(1);

  // Verify creating a Plan with Idea/Notes merges notes into goal and shows AI progress while submitting
  let releaseCreatePlan!: () => void;
  const createPlanGate = new Promise<void>((resolve) => {
    releaseCreatePlan = resolve;
  });
  let createPlanSeenResolve!: () => void;
  const createPlanSeen = new Promise<void>((resolve) => {
    createPlanSeenResolve = resolve;
  });
  let capturedCreateGoal = '';
  await page.route('**/api/v1/business-units/bu-alpha/plans', async (route) => {
    if (route.request().method() !== 'POST') {
      await route.continue();
      return;
    }
    const body = JSON.parse(route.request().postData() || '{}') as { goal?: string };
    capturedCreateGoal = body.goal || '';
    createPlanSeenResolve();
    await createPlanGate;
    await route.continue();
  });

  await page.getByTestId('s2-nav-new-plan').click();
  await page.getByTestId('s2-plan-title-input').fill('SSO Notes Integration Plan');
  await page.getByTestId('s2-plan-goal-input').fill('Align enterprise SAML checklist');
  await page.getByTestId('plan-idea-notes-input').fill('Customer meeting note: multi-IdP rollout');
  await page.getByTestId('s2-create-plan-btn').click();
  await createPlanSeen;
  await expect(page.getByTestId('plan-ai-progress')).toContainText(
    'Analyzing idea & generating Business questions...',
  );
  releaseCreatePlan();
  await expect(page.getByTestId('s2-plan-layers')).toContainText('business', { timeout: 10_000 });
  await page.unroute('**/api/v1/business-units/bu-alpha/plans');
  expect(capturedCreateGoal).toContain('Align enterprise SAML checklist');
  expect(capturedCreateGoal).toContain('Customer meeting note: multi-IdP rollout');

  // 6. Switch to multi-BU authorized approver (uria.buowner@example.com), verify multi-BU cards + stats, and Approve in To Answer
  await page.getByTestId('logout-btn').click();
  await loginAs(page, 'uria.buowner@example.com', 'usr-uria-owner');

  await expect(page.getByTestId('workspace-bu-cards')).toBeVisible({ timeout: 10_000 });
  await expect(page.getByTestId('workspace-bu-card-bu-alpha')).toBeVisible();
  await expect(page.getByTestId('workspace-bu-card-bu-beta')).toBeVisible();
  await expect(page.getByTestId('bu-card-seller-bu-alpha')).toContainText(/\d+ nodes/);
  await expect(page.getByTestId('bu-card-builder-bu-alpha')).toContainText(/\d+ nodes/);
  await expect(page.getByTestId('bu-card-operations-bu-alpha')).toContainText('1 reports');
  await expect(page.getByTestId('bu-card-seller-bu-beta')).toContainText('1 nodes');
  await expect(page.getByTestId('bu-card-operations-bu-beta')).toContainText('1 reports');
  await page.getByTestId('workspace-bu-card-bu-beta').click();
  await expect(page.getByTestId('bu-selector')).toHaveValue('bu-beta');
  await expect(page.getByTestId('s2-ops-feedback-panel')).toContainText('Beta Weekly Operations Pulse', { timeout: 10_000 });
  await page.getByTestId('workspace-bu-card-bu-alpha').click();
  await expect(page.getByTestId('bu-selector')).toHaveValue('bu-alpha');

  await page.getByTestId('s2-nav-to-answer').click();
  await expect(page.getByTestId('s2-to-answer-gates')).toBeVisible({ timeout: 10_000 });
  const approvableCard = page.getByTestId(`inline-gate-card-${firstGateId}`);
  await expect(approvableCard).toBeVisible({ timeout: 10_000 });
  await expect(page.getByTestId(`inline-gate-approve-${firstGateId}`)).toBeEnabled();
  await page.getByTestId(`inline-gate-approve-${firstGateId}`).click();

  await expect(page.getByTestId(`inline-gate-state-${firstGateId}`)).toContainText('active', {
    timeout: 10_000,
  });

  // 7. Verify Quick Chat view works cleanly
  await page.getByTestId('s2-nav-quick-chat').click();
  await expect(page.getByTestId('s2-quick-chat-view')).toBeVisible({ timeout: 10_000 });
  await page.getByTestId('s2-quick-chat-input').fill('What are our active enterprise SLA commitments?');
  await page.getByTestId('s2-quick-chat-submit').click();
  await expect(page.getByTestId('s2-quick-chat-answer')).toBeVisible({ timeout: 10_000 });

  expect(consoleErrors).toEqual([]);
  expect(pageErrors).toEqual([]);
});

// @bdd-scenario S2_S05_2
// AC-ASSERT: S2_S05_2 Real Chromium E2E intercepts and delays Stage 2 workspace overview responses for bu-beta during BU switch and cross-account logout/login, asserting stale bu-beta responses never overwrite active bu-alpha UI state and storage never contains plaintext PATs
test('S2_S05_2_FrontendRaceIsolationOnBUSwitchAndLogout', async ({ page }) => {
  recordDataSource(
    'S2_S05_2',
    'stage2-workspace.spec.ts::S2_S05_2_FrontendRaceIsolationOnBUSwitchAndLogout',
    'Playwright Chromium + page.route delayed Stage 2 API interception against real Go cmd/server',
  );

  const consoleErrors: string[] = [];
  const pageErrors: string[] = [];
  page.on('console', (msg) => {
    if (msg.type() === 'error') consoleErrors.push(msg.text());
  });
  page.on('pageerror', (err) => pageErrors.push(err.message));

  // Part A: Delayed bu-beta workspace/overview during BU switch back to bu-alpha
  let releaseSwitchBeta!: () => void;
  const switchBetaGate = new Promise<void>((resolve) => {
    releaseSwitchBeta = resolve;
  });
  let switchBetaSeenResolve!: () => void;
  const switchBetaSeen = new Promise<void>((resolve) => {
    switchBetaSeenResolve = resolve;
  });
  let switchBetaDoneResolve!: () => void;
  const switchBetaDone = new Promise<void>((resolve) => {
    switchBetaDoneResolve = resolve;
  });

  await page.route('**/api/v1/business-units/bu-beta/workspace/overview', async (route) => {
    const response = await route.fetch();
    const body = await response.text();
    switchBetaSeenResolve();
    await switchBetaGate;
    await route
      .fulfill({
        status: response.status(),
        headers: response.headers(),
        body,
      })
      .catch(() => {});
    switchBetaDoneResolve();
  });

  await page.goto(baseUrl, { waitUntil: 'domcontentloaded' });
  await loginAs(page, 'uria.buowner@example.com', 'usr-uria-owner');
  await expect(page.getByTestId('bu-selector')).toHaveValue('bu-alpha', { timeout: 10_000 });
  await expect(page.getByTestId('s2-ops-feedback-panel')).toContainText(
    'Alpha Weekly Operations Pulse',
    { timeout: 10_000 },
  );

  // Switch to bu-beta (held) then immediately back to bu-alpha
  await page.getByTestId('bu-selector').selectOption('bu-beta');
  await switchBetaSeen;
  await page.getByTestId('bu-selector').selectOption('bu-alpha');

  await expect(page.getByTestId('bu-selector')).toHaveValue('bu-alpha');
  await expect(page.getByTestId('s2-ops-feedback-panel')).toContainText(
    'Alpha Weekly Operations Pulse',
    { timeout: 10_000 },
  );

  // Release delayed bu-beta response and wait for fulfillment + paint before asserting
  releaseSwitchBeta();
  await switchBetaDone;
  await page.evaluate(() => new Promise((r) => requestAnimationFrame(() => r(undefined))));

  await expect(page.getByTestId('bu-selector')).toHaveValue('bu-alpha');
  await expect(page.getByTestId('s2-ops-feedback-panel')).toContainText(
    'Alpha Weekly Operations Pulse',
  );
  await expect(page.locator('body')).not.toContainText('Beta Weekly Operations Pulse');
  await expect(page.locator('body')).not.toContainText('BETA-S2-SECRET-888');

  await page.unroute('**/api/v1/business-units/bu-beta/workspace/overview');

  // Part B: Delayed Ops start-plan response during BU switch to bu-beta must never open stale Alpha plan
  let releaseStartPlan!: () => void;
  const startPlanGate = new Promise<void>((resolve) => {
    releaseStartPlan = resolve;
  });
  let startPlanSeenResolve!: () => void;
  const startPlanSeen = new Promise<void>((resolve) => {
    startPlanSeenResolve = resolve;
  });
  let startPlanDoneResolve!: () => void;
  const startPlanDone = new Promise<void>((resolve) => {
    startPlanDoneResolve = resolve;
  });

  await page.route('**/api/v1/business-units/bu-alpha/ops/feedback/*/start-plan', async (route) => {
    const response = await route.fetch();
    const body = await response.text();
    startPlanSeenResolve();
    await startPlanGate;
    await route
      .fulfill({
        status: response.status(),
        headers: response.headers(),
        body,
      })
      .catch(() => {});
    startPlanDoneResolve();
  });

  await page.getByTestId('s2-start-plan-fb-bu-alpha-001').click();
  await startPlanSeen;
  await page.getByTestId('bu-selector').selectOption('bu-beta');
  await expect(page.getByTestId('s2-ops-feedback-panel')).toContainText(
    'Beta Weekly Operations Pulse',
    { timeout: 10_000 },
  );

  releaseStartPlan();
  await startPlanDone;
  await page.evaluate(() => new Promise((r) => requestAnimationFrame(() => r(undefined))));

  await expect(page.getByTestId('bu-selector')).toHaveValue('bu-beta');
  await expect(page.getByTestId('s2-plan-workbench')).toHaveCount(0);
  await expect(page.getByTestId('s2-ops-feedback-panel')).toContainText(
    'Beta Weekly Operations Pulse',
  );

  await page.unroute('**/api/v1/business-units/bu-alpha/ops/feedback/*/start-plan');
  await page.getByTestId('bu-selector').selectOption('bu-alpha');
  await expect(page.getByTestId('s2-ops-feedback-panel')).toContainText(
    'Alpha Weekly Operations Pulse',
    { timeout: 10_000 },
  );

  // Part C: Delayed bu-beta workspace/overview during logout and re-login as bu-alpha-only builder
  let releaseLogoutBeta!: () => void;
  const logoutBetaGate = new Promise<void>((resolve) => {
    releaseLogoutBeta = resolve;
  });
  let logoutBetaSeenResolve!: () => void;
  const logoutBetaSeen = new Promise<void>((resolve) => {
    logoutBetaSeenResolve = resolve;
  });
  let logoutBetaDoneResolve!: () => void;
  const logoutBetaDone = new Promise<void>((resolve) => {
    logoutBetaDoneResolve = resolve;
  });

  await page.route('**/api/v1/business-units/bu-beta/workspace/overview', async (route) => {
    const response = await route.fetch();
    const body = await response.text();
    logoutBetaSeenResolve();
    await logoutBetaGate;
    await route
      .fulfill({
        status: response.status(),
        headers: response.headers(),
        body,
      })
      .catch(() => {});
    logoutBetaDoneResolve();
  });

  await page.getByTestId('bu-selector').selectOption('bu-beta');
  await logoutBetaSeen;
  await page.getByTestId('logout-btn').click();

  await loginAs(page, 'dev.builder@example.com', 'usr-alpha-builder');
  await expect(page.getByTestId('bu-selector')).toHaveValue('bu-alpha', { timeout: 10_000 });
  await expect(page.getByTestId('s2-ops-feedback-panel')).toContainText(
    'Alpha Weekly Operations Pulse',
    { timeout: 10_000 },
  );

  // Release delayed bu-beta response from previous session and verify zero leakage
  releaseLogoutBeta();
  await logoutBetaDone;
  await page.evaluate(() => new Promise((r) => requestAnimationFrame(() => r(undefined))));

  await expect(page.getByTestId('current-user-info')).toContainText('usr-alpha-builder');
  await expect(page.getByTestId('s2-ops-feedback-panel')).toContainText(
    'Alpha Weekly Operations Pulse',
  );
  await expect(page.locator('body')).not.toContainText('Beta Weekly Operations Pulse');
  await expect(page.locator('body')).not.toContainText('BETA-S2-SECRET-888');

  // Verify localStorage and sessionStorage contain no PATs or raw pat_ prefixes
  const storageDump = await page.evaluate(() => ({
    local: JSON.stringify(window.localStorage),
    session: JSON.stringify(window.sessionStorage),
  }));
  expect(storageDump.local).not.toContain('pat_');
  expect(storageDump.session).not.toContain('pat_');

  expect(consoleErrors).toEqual([]);
  expect(pageErrors).toEqual([]);
});
