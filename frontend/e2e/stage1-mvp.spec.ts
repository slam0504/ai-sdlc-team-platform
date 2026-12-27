import { test, expect } from '@playwright/test';
import fs from 'node:fs';
import path from 'node:path';
import { startTestEnvironment, type TestEnvironment } from './helpers/test-server';

let env: TestEnvironment | null = null;
let baseUrl = '';

test.beforeAll(async () => {
  env = await startTestEnvironment({
    schemaPrefix: 'p5_e2e',
    binaryPrefix: 'e2e-api-server',
    seeds: [
      {
        buId: 'bu-alpha',
        title: 'ALPHA-E2E-SEED-101',
        summary: 'Seeded Alpha baseline promise for E2E verification',
        visibilityGroup: 'grp-alpha-core',
      },
      {
        buId: 'bu-beta',
        title: 'BETA-E2E-SECRET-999',
        summary: 'Confidential Beta roadmap secret never exposed to Alpha',
        visibilityGroup: 'grp-beta-core',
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

  await expect(page.getByTestId('s2-workspace-shell')).toBeVisible({ timeout: 10_000 });
  await page.getByTestId('s2-nav-governance-toggle').click();
  await expect(page.getByTestId('current-user-info')).toBeVisible({ timeout: 10_000 });
  await expect(page.getByTestId('current-user-info')).toContainText('usr-alpha-builder');
  await expect(page.getByTestId('current-user-info')).toContainText('bu-alpha');

  // 2. Open Stage 1 Decision Board via Governance dock and create a new promise node
  await page.getByTestId('nav-board').click();
  await expect(page.getByTestId('node-list')).toContainText('ALPHA-E2E-SEED-101', { timeout: 10_000 });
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
