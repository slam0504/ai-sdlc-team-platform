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

async function createNodeViaApi(
  apiBaseUrl: string,
  token: string,
  title: string,
): Promise<string> {
  const res = await fetch(`${apiBaseUrl}/api/v1/business-units/bu-alpha/decision-nodes`, {
    method: 'POST',
    headers: {
      'Content-Type': 'application/json',
      Authorization: `Bearer ${token}`,
      'If-Match': '"0"',
      'Idempotency-Key': crypto.randomUUID(),
    },
    body: JSON.stringify({
      node_type: 'spec',
      title,
      summary: `${title} summary`,
      visibility_group: 'grp-alpha-core',
      rules: ['Baseline structural rule'],
      corner_cases: ['Baseline corner case'],
    }),
  });
  if (res.status !== 201) {
    throw new Error(`create node ${title} failed: ${res.status} ${await res.text()}`);
  }
  return ((await res.json()) as { node_id: string }).node_id;
}

async function registerAttachmentViaApi(
  apiBaseUrl: string,
  token: string,
  nodeId: string,
  fileName: string,
  sha256Digest: string,
): Promise<void> {
  const res = await fetch(
    `${apiBaseUrl}/api/v1/business-units/bu-alpha/decision-nodes/${encodeURIComponent(nodeId)}/attachments`,
    {
      method: 'POST',
      headers: {
        'Content-Type': 'application/json',
        Authorization: `Bearer ${token}`,
      },
      body: JSON.stringify({
        file_name: fileName,
        doc_revision: 'Rev.A',
        sha256_digest: sha256Digest,
        mime_type: 'application/pdf',
        size_bytes: 2048,
      }),
    },
  );
  if (res.status !== 201) {
    throw new Error(`register attachment failed: ${res.status} ${await res.text()}`);
  }
}

async function openGateInbox(page: Page) {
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
    schemaPrefix: 'gate1_att_race_e2e',
    binaryPrefix: 'gate1-att-race-server',
    seeds: [
      {
        buId: 'bu-alpha',
        title: 'RACE-SEED-NODE',
        summary: 'Seed node for Gate1 attachment switch race regression test',
        visibilityGroup: 'grp-alpha-core',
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

test('clears previous node attachment options and auto-bound spec_manifest while target node request is delayed', async ({
  page,
}) => {
  if (!env) throw new Error('test environment not initialized');

  const consoleErrors: string[] = [];
  const pageErrors: string[] = [];
  page.on('console', (msg) => {
    if (msg.type() === 'error') consoleErrors.push(msg.text());
  });
  page.on('pageerror', (err) => pageErrors.push(err.message));

  const builderToken = await devLoginApi(env.apiBaseUrl, 'dev.builder@example.com');
  const nodeAId = await createNodeViaApi(env.apiBaseUrl, builderToken, 'RACE-NODE-A-WITH-ATT');
  const nodeBId = await createNodeViaApi(env.apiBaseUrl, builderToken, 'RACE-NODE-B-NO-ATT');
  const shaA = `sha256:${'a'.repeat(64)}`;
  await registerAttachmentViaApi(env.apiBaseUrl, builderToken, nodeAId, 'node-a-drawing.pdf', shaA);

  await loginAs(page, 'dev.builder@example.com', 'Alex (Alpha Builder)');
  await openGateInbox(page);

  await page.getByTestId('gate-id-select').selectOption('Gate1');
  await page.getByTestId('gate-target-node-select').selectOption(nodeAId);

  const attSelect = page.getByTestId('gate1-attachment-select');
  await expect(attSelect).toBeVisible({ timeout: 10_000 });
  await attSelect.selectOption(shaA);

  await expect(page.getByTestId('gate-field-spec_manifest')).toHaveValue(shaA);
  await expect(page.getByTestId('gate-bindings-input')).toHaveValue(new RegExp(shaA));

  // Delay node B's GET .../attachments response to reproduce the race window
  let markNodeBRequested!: () => void;
  const nodeBRequestSeen = new Promise<void>((resolve) => {
    markNodeBRequested = resolve;
  });
  let releaseNodeB!: () => void;
  const nodeBGate = new Promise<void>((resolve) => {
    releaseNodeB = resolve;
  });

  const nodeBAttPattern = `**/api/v1/business-units/bu-alpha/decision-nodes/${nodeBId}/attachments`;
  await page.route(nodeBAttPattern, async (route) => {
    if (route.request().method() === 'GET') {
      markNodeBRequested();
      await nodeBGate;
    }
    await route.continue();
  });

  const nodeBResponsePromise = page.waitForResponse(
    (res) =>
      res.url().includes(`/decision-nodes/${nodeBId}/attachments`) &&
      res.request().method() === 'GET',
  );

  // Switch target node from A to B
  await page.getByTestId('gate-target-node-select').selectOption(nodeBId);
  await nodeBRequestSeen;

  // Before node B returns: old attachment dropdown must disappear immediately and auto-bound A hash must not remain
  await expect(page.getByTestId('gate1-attachment-select')).toHaveCount(0);
  await expect(page.getByTestId('gate-field-spec_manifest')).toHaveValue('');
  await expect(page.getByTestId('gate-bindings-input')).toHaveValue('');

  // Release node B's empty attachment list response from the real backend
  releaseNodeB();
  const nodeBRes = await nodeBResponsePromise;
  expect(nodeBRes.status()).toBe(200);
  const nodeBBody = (await nodeBRes.json()) as { items: unknown[] };
  expect(nodeBBody.items).toEqual([]);

  // After node B returns empty list: still no dropdown and no residual A hash
  await expect(page.getByTestId('gate1-attachment-select')).toHaveCount(0);
  await expect(page.getByTestId('gate-field-spec_manifest')).toHaveValue('');
  await expect(page.getByTestId('gate-bindings-input')).toHaveValue('');

  await page.unroute(nodeBAttPattern);

  expect(consoleErrors).toEqual([]);
  expect(pageErrors).toEqual([]);
});

test('ignores stale response from previous node after switching to a new node', async ({
  page,
}) => {
  if (!env) throw new Error('test environment not initialized');

  const consoleErrors: string[] = [];
  const pageErrors: string[] = [];
  page.on('console', (msg) => {
    if (msg.type() === 'error') consoleErrors.push(msg.text());
  });
  page.on('pageerror', (err) => pageErrors.push(err.message));

  const builderToken = await devLoginApi(env.apiBaseUrl, 'dev.builder@example.com');
  const nodeAId = await createNodeViaApi(env.apiBaseUrl, builderToken, 'STALE-NODE-A-WITH-ATT');
  const nodeBId = await createNodeViaApi(env.apiBaseUrl, builderToken, 'STALE-NODE-B-NO-ATT');
  const shaA = `sha256:${'c'.repeat(64)}`;
  await registerAttachmentViaApi(env.apiBaseUrl, builderToken, nodeAId, 'stale-a.pdf', shaA);

  await loginAs(page, 'dev.builder@example.com', 'Alex (Alpha Builder)');
  await openGateInbox(page);
  await page.getByTestId('gate-id-select').selectOption('Gate1');

  let markNodeARequested!: () => void;
  const nodeARequestSeen = new Promise<void>((resolve) => {
    markNodeARequested = resolve;
  });
  let releaseNodeA!: () => void;
  const nodeAGate = new Promise<void>((resolve) => {
    releaseNodeA = resolve;
  });

  const nodeAAttPattern = `**/api/v1/business-units/bu-alpha/decision-nodes/${nodeAId}/attachments`;
  await page.route(nodeAAttPattern, async (route) => {
    if (route.request().method() === 'GET') {
      markNodeARequested();
      await nodeAGate;
    }
    await route.continue().catch(() => {
      // Request may already be aborted by AbortController when switching to node B.
    });
  });

  await page.getByTestId('gate-target-node-select').selectOption(nodeAId);
  await nodeARequestSeen;

  // Switch to node B while node A is still in flight; wait for B's empty list to finish
  const nodeBResponsePromise = page.waitForResponse(
    (res) =>
      res.url().includes(`/decision-nodes/${nodeBId}/attachments`) &&
      res.request().method() === 'GET',
  );
  await page.getByTestId('gate-target-node-select').selectOption(nodeBId);
  const nodeBRes = await nodeBResponsePromise;
  expect(nodeBRes.status()).toBe(200);
  await expect(page.getByTestId('gate1-attachment-select')).toHaveCount(0);

  // Release node A's delayed response; it must not overwrite node B's empty attachment state
  releaseNodeA();
  await page.waitForTimeout(200);
  await expect(page.getByTestId('gate1-attachment-select')).toHaveCount(0);
  await expect(page.getByTestId('gate-field-spec_manifest')).toHaveValue('');

  await page.unroute(nodeAAttPattern);

  expect(consoleErrors).toEqual([]);
  expect(pageErrors).toEqual([]);
});

test('does not restore previous node auto-bound spec_manifest when resetting invalid JSON after switching nodes', async ({
  page,
}) => {
  if (!env) throw new Error('test environment not initialized');

  const consoleErrors: string[] = [];
  const pageErrors: string[] = [];
  page.on('console', (msg) => {
    if (msg.type() === 'error') consoleErrors.push(msg.text());
  });
  page.on('pageerror', (err) => pageErrors.push(err.message));

  const builderToken = await devLoginApi(env.apiBaseUrl, 'dev.builder@example.com');
  const nodeAId = await createNodeViaApi(env.apiBaseUrl, builderToken, 'RESET-NODE-A-WITH-ATT');
  const nodeBId = await createNodeViaApi(env.apiBaseUrl, builderToken, 'RESET-NODE-B-NO-ATT');
  const shaA = `sha256:${'d'.repeat(64)}`;
  const baseCommit = '1234567890abcdef1234567890abcdef12345678';
  await registerAttachmentViaApi(env.apiBaseUrl, builderToken, nodeAId, 'reset-a.pdf', shaA);

  await loginAs(page, 'dev.builder@example.com', 'Alex (Alpha Builder)');
  await openGateInbox(page);
  await page.getByTestId('gate-id-select').selectOption('Gate1');
  await page.getByTestId('gate-target-node-select').selectOption(nodeAId);

  const attSelect = page.getByTestId('gate1-attachment-select');
  await expect(attSelect).toBeVisible({ timeout: 10_000 });
  await attSelect.selectOption(shaA);
  await page.getByTestId('gate-field-base_commit').fill(baseCommit);

  await expect(page.getByTestId('gate-field-spec_manifest')).toHaveValue(shaA);
  await expect(page.getByTestId('gate-field-base_commit')).toHaveValue(baseCommit);

  // Open advanced JSON editor and delete trailing '}' to produce invalid JSON
  await page.getByTestId('gate-bindings-json-toggle').locator('summary').click();
  const bindingsInput = page.getByTestId('gate-bindings-input');
  const validJson = await bindingsInput.inputValue();
  const invalidJson = validJson.replace(/\}\s*$/, '');
  expect(invalidJson).not.toBe(validJson);
  await bindingsInput.fill(invalidJson);

  await expect(page.getByTestId('gate-json-invalid-warning')).toBeVisible();
  await expect(page.getByTestId('gate-field-spec_manifest')).toBeDisabled();

  // Switch from node A to node B
  const nodeBResponsePromise = page.waitForResponse(
    (res) =>
      res.url().includes(`/decision-nodes/${nodeBId}/attachments`) &&
      res.request().method() === 'GET',
  );
  await page.getByTestId('gate-target-node-select').selectOption(nodeBId);
  const nodeBRes = await nodeBResponsePromise;
  expect(nodeBRes.status()).toBe(200);

  // Invalid JSON draft and warning must remain preserved, while spec_manifest is already cleared
  await expect(page.getByTestId('gate1-attachment-select')).toHaveCount(0);
  await expect(page.getByTestId('gate-json-invalid-warning')).toBeVisible();
  await expect(bindingsInput).toHaveValue(invalidJson);
  await expect(page.getByTestId('gate-field-spec_manifest')).toHaveValue('');
  await expect(page.getByTestId('gate-field-base_commit')).toHaveValue(baseCommit);

  // Discard invalid JSON and restore from structured form values
  await page.getByTestId('gate-json-reset-btn').click();

  await expect(page.getByTestId('gate-json-invalid-warning')).toHaveCount(0);
  await expect(page.getByTestId('gate-field-spec_manifest')).toHaveValue('');
  await expect(page.getByTestId('gate-field-base_commit')).toHaveValue(baseCommit);

  const restoredJson = await bindingsInput.inputValue();
  expect(restoredJson).not.toContain(shaA);
  expect(restoredJson).not.toContain('spec_manifest');
  expect(JSON.parse(restoredJson)).toEqual({ base_commit: baseCommit });

  // Submitting Gate1 for node B must not carry node A's sha256 hash and must be rejected without spec_manifest
  const openGateResponsePromise = page.waitForResponse(
    (res) =>
      res.url().includes('/api/v1/business-units/bu-alpha/gates') &&
      res.request().method() === 'POST',
  );
  await page.getByTestId('open-gate-btn').click();
  const openGateRes = await openGateResponsePromise;
  const sentPayload = openGateRes.request().postDataJSON() as {
    target_aggregate_id: string;
    bindings: Record<string, unknown>;
  };
  expect(sentPayload.target_aggregate_id).toBe(nodeBId);
  expect(sentPayload.bindings.spec_manifest).toBeUndefined();
  expect(sentPayload.bindings).toEqual({ base_commit: baseCommit });
  expect(openGateRes.status()).toBe(422);

  await expect(page.getByTestId('error-alert')).toBeVisible();
  await expect(page.getByTestId('gate-list')).not.toContainText(shaA);

  const unexpectedConsoleErrors = consoleErrors.filter(
    (err) => !err.includes('status of 422 (Unprocessable Entity)'),
  );
  expect(unexpectedConsoleErrors).toEqual([]);
  expect(pageErrors).toEqual([]);
});

test('strips stale previous node auto-bound spec_manifest when repairing invalid JSON syntax after switching nodes', async ({
  page,
}) => {
  if (!env) throw new Error('test environment not initialized');

  const consoleErrors: string[] = [];
  const pageErrors: string[] = [];
  page.on('console', (msg) => {
    if (msg.type() === 'error') consoleErrors.push(msg.text());
  });
  page.on('pageerror', (err) => pageErrors.push(err.message));

  const builderToken = await devLoginApi(env.apiBaseUrl, 'dev.builder@example.com');
  const nodeAId = await createNodeViaApi(env.apiBaseUrl, builderToken, 'REPAIR-NODE-A-WITH-ATT');
  const nodeBId = await createNodeViaApi(env.apiBaseUrl, builderToken, 'REPAIR-NODE-B-NO-ATT');
  const shaA = `sha256:${'e'.repeat(64)}`;
  const baseCommit = 'abcdef1234567890abcdef1234567890abcdef12';
  await registerAttachmentViaApi(env.apiBaseUrl, builderToken, nodeAId, 'repair-a.pdf', shaA);

  await loginAs(page, 'dev.builder@example.com', 'Alex (Alpha Builder)');
  await openGateInbox(page);
  await page.getByTestId('gate-id-select').selectOption('Gate1');
  await page.getByTestId('gate-target-node-select').selectOption(nodeAId);

  const attSelect = page.getByTestId('gate1-attachment-select');
  await expect(attSelect).toBeVisible({ timeout: 10_000 });
  await attSelect.selectOption(shaA);
  await page.getByTestId('gate-field-base_commit').fill(baseCommit);

  // Open advanced JSON editor and delete trailing '}' to produce invalid JSON
  await page.getByTestId('gate-bindings-json-toggle').locator('summary').click();
  const bindingsInput = page.getByTestId('gate-bindings-input');
  const validJson = await bindingsInput.inputValue();
  const invalidJson = validJson.replace(/\}\s*$/, '');
  expect(invalidJson).not.toBe(validJson);
  await bindingsInput.fill(invalidJson);

  await expect(page.getByTestId('gate-json-invalid-warning')).toBeVisible();

  // Switch from node A to node B
  const nodeBResponsePromise = page.waitForResponse(
    (res) =>
      res.url().includes(`/decision-nodes/${nodeBId}/attachments`) &&
      res.request().method() === 'GET',
  );
  await page.getByTestId('gate-target-node-select').selectOption(nodeBId);
  const nodeBRes = await nodeBResponsePromise;
  expect(nodeBRes.status()).toBe(200);

  // Invalid JSON draft must remain preserved while structured spec_manifest is cleared
  await expect(page.getByTestId('gate1-attachment-select')).toHaveCount(0);
  await expect(page.getByTestId('gate-json-invalid-warning')).toBeVisible();
  await expect(bindingsInput).toHaveValue(invalidJson);
  await expect(page.getByTestId('gate-field-spec_manifest')).toHaveValue('');

  // Repair ONLY the trailing '}' without manually deleting node A's sha256 hash
  await bindingsInput.fill(`${invalidJson}}`);

  // System must automatically strip stale node A spec_manifest while preserving base_commit
  await expect(page.getByTestId('gate-json-invalid-warning')).toHaveCount(0);
  await expect(page.getByTestId('gate-field-spec_manifest')).toHaveValue('');
  await expect(page.getByTestId('gate-field-base_commit')).toHaveValue(baseCommit);

  const repairedJson = await bindingsInput.inputValue();
  expect(repairedJson).not.toContain(shaA);
  expect(repairedJson).not.toContain('spec_manifest');
  expect(JSON.parse(repairedJson)).toEqual({ base_commit: baseCommit });

  // Submitting Gate1 for node B must not carry node A's sha256 hash and must be rejected (422)
  const openGateResponsePromise = page.waitForResponse(
    (res) =>
      res.url().includes('/api/v1/business-units/bu-alpha/gates') &&
      res.request().method() === 'POST',
  );
  await page.getByTestId('open-gate-btn').click();
  const openGateRes = await openGateResponsePromise;
  const sentPayload = openGateRes.request().postDataJSON() as {
    target_aggregate_id: string;
    bindings: Record<string, unknown>;
  };
  expect(sentPayload.target_aggregate_id).toBe(nodeBId);
  expect(sentPayload.bindings.spec_manifest).toBeUndefined();
  expect(sentPayload.bindings).toEqual({ base_commit: baseCommit });
  expect(openGateRes.status()).toBe(422);

  await expect(page.getByTestId('error-alert')).toBeVisible();
  await expect(page.getByTestId('gate-list')).not.toContainText(shaA);

  const unexpectedConsoleErrors = consoleErrors.filter(
    (err) => !err.includes('status of 422 (Unprocessable Entity)'),
  );
  expect(unexpectedConsoleErrors).toEqual([]);
  expect(pageErrors).toEqual([]);
});

test('clears auto-bound spec_manifest immediately when deselecting attachment before switching nodes', async ({
  page,
}) => {
  if (!env) throw new Error('test environment not initialized');

  const consoleErrors: string[] = [];
  const pageErrors: string[] = [];
  page.on('console', (msg) => {
    if (msg.type() === 'error') consoleErrors.push(msg.text());
  });
  page.on('pageerror', (err) => pageErrors.push(err.message));

  const builderToken = await devLoginApi(env.apiBaseUrl, 'dev.builder@example.com');
  const nodeAId = await createNodeViaApi(env.apiBaseUrl, builderToken, 'DESELECT-NODE-A-WITH-ATT');
  const nodeBId = await createNodeViaApi(env.apiBaseUrl, builderToken, 'DESELECT-NODE-B-NO-ATT');
  const shaA = `sha256:${'f'.repeat(64)}`;
  const baseCommit = 'fedcba0987654321fedcba0987654321fedcba09';
  await registerAttachmentViaApi(env.apiBaseUrl, builderToken, nodeAId, 'deselect-a.pdf', shaA);

  await loginAs(page, 'dev.builder@example.com', 'Alex (Alpha Builder)');
  await openGateInbox(page);
  await page.getByTestId('gate-id-select').selectOption('Gate1');
  await page.getByTestId('gate-target-node-select').selectOption(nodeAId);

  const attSelect = page.getByTestId('gate1-attachment-select');
  await expect(attSelect).toBeVisible({ timeout: 10_000 });
  await attSelect.selectOption(shaA);
  await page.getByTestId('gate-field-base_commit').fill(baseCommit);

  await expect(page.getByTestId('gate-field-spec_manifest')).toHaveValue(shaA);
  await expect(page.getByTestId('gate-field-base_commit')).toHaveValue(baseCommit);

  // Deselect attachment back to the blank option without manually clearing spec_manifest
  await attSelect.selectOption('');

  await expect(attSelect).toHaveValue('');
  await expect(page.getByTestId('gate-field-spec_manifest')).toHaveValue('');
  await expect(page.getByTestId('gate-field-base_commit')).toHaveValue(baseCommit);

  const bindingsInput = page.getByTestId('gate-bindings-input');
  const clearedJson = await bindingsInput.inputValue();
  expect(clearedJson).not.toContain(shaA);
  expect(clearedJson).not.toContain('spec_manifest');
  expect(JSON.parse(clearedJson)).toEqual({ base_commit: baseCommit });

  // Switch from node A to node B
  const nodeBResponsePromise = page.waitForResponse(
    (res) =>
      res.url().includes(`/decision-nodes/${nodeBId}/attachments`) &&
      res.request().method() === 'GET',
  );
  await page.getByTestId('gate-target-node-select').selectOption(nodeBId);
  const nodeBRes = await nodeBResponsePromise;
  expect(nodeBRes.status()).toBe(200);

  await expect(page.getByTestId('gate1-attachment-select')).toHaveCount(0);
  await expect(page.getByTestId('gate-field-spec_manifest')).toHaveValue('');
  await expect(page.getByTestId('gate-field-base_commit')).toHaveValue(baseCommit);
  const afterSwitchJson = await bindingsInput.inputValue();
  expect(afterSwitchJson).not.toContain(shaA);
  expect(JSON.parse(afterSwitchJson)).toEqual({ base_commit: baseCommit });

  // Submitting Gate1 for node B must not carry node A's sha256 hash and must be rejected (422)
  const openGateResponsePromise = page.waitForResponse(
    (res) =>
      res.url().includes('/api/v1/business-units/bu-alpha/gates') &&
      res.request().method() === 'POST',
  );
  await page.getByTestId('open-gate-btn').click();
  const openGateRes = await openGateResponsePromise;
  const sentPayload = openGateRes.request().postDataJSON() as {
    target_aggregate_id: string;
    bindings: Record<string, unknown>;
  };
  expect(sentPayload.target_aggregate_id).toBe(nodeBId);
  expect(sentPayload.bindings.spec_manifest).toBeUndefined();
  expect(sentPayload.bindings).toEqual({ base_commit: baseCommit });
  expect(openGateRes.status()).toBe(422);

  await expect(page.getByTestId('error-alert')).toBeVisible();
  await expect(page.getByTestId('gate-list')).not.toContainText(shaA);

  const unexpectedConsoleErrors = consoleErrors.filter(
    (err) => !err.includes('status of 422 (Unprocessable Entity)'),
  );
  expect(unexpectedConsoleErrors).toEqual([]);
  expect(pageErrors).toEqual([]);
});
