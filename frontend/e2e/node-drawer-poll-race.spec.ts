import { test, expect, type Page } from '@playwright/test';
import crypto from 'node:crypto';
import { startTestEnvironment, type TestEnvironment } from './helpers/test-server';

let env: TestEnvironment | null = null;
let baseUrl = '';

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

test.beforeAll(async () => {
  env = await startTestEnvironment({
    schemaPrefix: 'poll_race_e2e',
    binaryPrefix: 'poll-race-api-server',
    seeds: [
      {
        buId: 'bu-alpha',
        title: 'ALPHA-POLL-RACE-SEED-101',
        summary: 'Alpha v1 summary before concurrent edit',
        visibilityGroup: 'grp-alpha-core',
        rules: ['v1 baseline rule'],
        cornerCases: ['v1 baseline edge case'],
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

test('NodeDetailDrawer in-flight poll v2 response must not advance v1 draft past 409 conflict', async ({
  page,
}) => {
  if (!env) throw new Error('test environment not initialized');

  const consoleErrors: string[] = [];
  const pageErrors: string[] = [];
  page.on('console', (msg) => {
    if (msg.type() === 'error') consoleErrors.push(msg.text());
  });
  page.on('pageerror', (err) => pageErrors.push(err.message));

  const sellerToken = await devLoginApi(env.apiBaseUrl, 'eason.seller@example.com');
  const builderToken = await devLoginApi(env.apiBaseUrl, 'dev.builder@example.com');

  const listRes = await fetch(`${env.apiBaseUrl}/api/v1/business-units/bu-alpha/decision-nodes`, {
    headers: { Authorization: `Bearer ${sellerToken}` },
  });
  expect(listRes.status).toBe(200);
  const listJson = (await listRes.json()) as {
    items: Array<{ node_id: string; title: string; aggregate_version: number }>;
  };
  const targetNode = listJson.items.find((n) => n.title === 'ALPHA-POLL-RACE-SEED-101');
  if (!targetNode) throw new Error('seeded node ALPHA-POLL-RACE-SEED-101 not found');
  const nodeId = targetNode.node_id;
  expect(targetNode.aggregate_version).toBe(1);

  let pollStartedResolve!: () => void;
  const pollStarted = new Promise<void>((resolve) => {
    pollStartedResolve = resolve;
  });
  let releasePollGate!: () => void;
  const pollGate = new Promise<void>((resolve) => {
    releasePollGate = resolve;
  });
  let pollReleasedResolve!: () => void;
  const pollReleased = new Promise<void>((resolve) => {
    pollReleasedResolve = resolve;
  });

  let nodeGetCount = 0;
  await page.route(
    `**/api/v1/business-units/bu-alpha/decision-nodes/${encodeURIComponent(nodeId)}`,
    async (route) => {
      if (route.request().method() !== 'GET') {
        await route.continue();
        return;
      }
      nodeGetCount += 1;
      if (nodeGetCount === 1) {
        await route.continue();
        return;
      }
      if (nodeGetCount === 2) {
        pollStartedResolve();
        await pollGate;
        // Fetch the v2 payload from backend and attempt to deliver it as the delayed poll response
        const latestRes = await fetch(
          `${env!.apiBaseUrl}/api/v1/business-units/bu-alpha/decision-nodes/${encodeURIComponent(nodeId)}`,
          { headers: { Authorization: `Bearer ${sellerToken}` } },
        );
        const latestBody = await latestRes.text();
        await route
          .fulfill({
            status: latestRes.status,
            contentType: 'application/json',
            body: latestBody,
          })
          .catch(() => {});
        pollReleasedResolve();
        return;
      }
      await route.continue();
    },
  );

  // 1. User A logs in and opens the v1 node drawer
  await loginAs(page, 'eason.seller@example.com', 'Eason (Seller)');
  const nodeSelector = '[data-testid^="s2-map-node-"][aria-label^="ALPHA-POLL-RACE-SEED-101"]';
  await expect(page.locator(nodeSelector).first()).toBeVisible({ timeout: 10_000 });
  await page.locator(nodeSelector).first().click();

  const drawer = page.getByTestId('s2-node-drawer');
  await expect(drawer).toBeVisible({ timeout: 10_000 });
  await expect(drawer).toContainText('Alpha v1 summary before concurrent edit');
  await expect(drawer).toContainText('第 1 版');

  // 2. Wait until the background poll GET .../decision-nodes/{id} is in flight
  await pollStarted;

  // 3. While A's poll is in flight, User B revises the node to v2 on the backend
  const v2Summary = 'Builder B committed remote v2 summary';
  const reviseBRes = await fetch(
    `${env.apiBaseUrl}/api/v1/business-units/bu-alpha/decision-nodes/${encodeURIComponent(nodeId)}`,
    {
      method: 'PATCH',
      headers: {
        'Content-Type': 'application/json',
        Authorization: `Bearer ${builderToken}`,
        'If-Match': '"1"',
        'Idempotency-Key': crypto.randomUUID(),
      },
      body: JSON.stringify({
        title: 'ALPHA-POLL-RACE-SEED-101',
        summary: v2Summary,
        rules: ['v2 remote rule'],
        corner_cases: ['v2 remote edge case'],
      }),
    },
  );
  expect(reviseBRes.status).toBe(200);
  const v2Node = (await reviseBRes.json()) as { aggregate_version: number; summary: string };
  expect(v2Node.aggregate_version).toBe(2);

  // 4. Simultaneously, User A enters edit mode (draft comes from v1)
  await page.getByTestId('s2-node-drawer-revise-btn').click();
  await expect(page.locator('#s2-drawer-edit-summary')).toHaveValue(
    'Alpha v1 summary before concurrent edit',
  );

  // 5. Release the delayed poll response (carrying v2) and wait for any pending browser ticks
  releasePollGate();
  await pollReleased;
  await page.waitForTimeout(300);

  // 6. User A submits their v1-derived draft; PATCH must still send If-Match: "1" and receive 409
  const staleDraftSummary = 'Seller A stale v1 draft must not silently overwrite v2';
  await page.locator('#s2-drawer-edit-summary').fill(staleDraftSummary);

  const patchReqPromise = page.waitForRequest(
    (req) =>
      req.url().includes(`/decision-nodes/${encodeURIComponent(nodeId)}`) &&
      req.method() === 'PATCH',
  );
  const patchRespPromise = page.waitForResponse(
    (res) =>
      res.url().includes(`/decision-nodes/${encodeURIComponent(nodeId)}`) &&
      res.request().method() === 'PATCH',
  );
  await page.getByTestId('s2-node-drawer-save-btn').click();

  const patchReq = await patchReqPromise;
  const patchResp = await patchRespPromise;
  expect(patchReq.headers()['if-match']).toBe('"1"');
  expect(patchResp.status()).toBe(409);

  await expect(page.getByTestId('s2-conflict-load-latest-btn')).toBeVisible({ timeout: 10_000 });

  // 7. Verify database still holds User B's v2 content and was not overwritten by A's v1 draft
  const verifyRes = await fetch(
    `${env.apiBaseUrl}/api/v1/business-units/bu-alpha/decision-nodes/${encodeURIComponent(nodeId)}`,
    { headers: { Authorization: `Bearer ${sellerToken}` } },
  );
  expect(verifyRes.status).toBe(200);
  const persisted = (await verifyRes.json()) as { aggregate_version: number; summary: string };
  expect(persisted.aggregate_version).toBe(2);
  expect(persisted.summary).toBe(v2Summary);

  const unexpectedConsoleErrors = consoleErrors.filter((e) => !e.includes('409'));
  expect(unexpectedConsoleErrors).toEqual([]);
  expect(pageErrors).toEqual([]);
});
