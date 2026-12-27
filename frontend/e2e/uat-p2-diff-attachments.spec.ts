import { test, expect, type Page } from '@playwright/test';
import crypto from 'node:crypto';
import fs from 'node:fs';
import path from 'node:path';
import { Client } from 'pg';
import { startTestEnvironment, type TestEnvironment } from './helpers/test-server';

let env: TestEnvironment | null = null;
let baseUrl = '';

const DEFAULT_TEST_DB_URL = 'postgres://sdlc:sdlc@127.0.0.1:54329/sdlc_test?sslmode=disable';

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

async function createNodeViaApi(
  apiBaseUrl: string,
  token: string,
  params: {
    buId: string;
    title: string;
    summary: string;
    visibilityGroup: string;
    rules?: string[];
    cornerCases?: string[];
  },
): Promise<{ nodeId: string; version: number }> {
  const res = await fetch(
    `${apiBaseUrl}/api/v1/business-units/${encodeURIComponent(params.buId)}/decision-nodes`,
    {
      method: 'POST',
      headers: {
        'Content-Type': 'application/json',
        Authorization: `Bearer ${token}`,
        'If-Match': '"0"',
        'Idempotency-Key': crypto.randomUUID(),
      },
      body: JSON.stringify({
        node_type: 'spec',
        title: params.title,
        summary: params.summary,
        visibility_group: params.visibilityGroup,
        rules: params.rules ?? ['Baseline construction spec rule'],
        corner_cases: params.cornerCases ?? ['Baseline corner case'],
      }),
    },
  );
  if (res.status !== 201) {
    throw new Error(`create node ${params.title} failed: ${res.status} ${await res.text()}`);
  }
  const data = (await res.json()) as { node_id: string; aggregate_version: number };
  return { nodeId: data.node_id, version: data.aggregate_version };
}

async function openNodeDrawerFromMap(page: Page, nodeId: string) {
  await page.getByTestId('s2-nav-projects').click();
  await expect(page.getByTestId('s2-workspace-map-svg')).toBeVisible({ timeout: 10_000 });
  const nodeCard = page.getByTestId(`s2-map-node-${nodeId}`);
  await expect(nodeCard).toBeVisible({ timeout: 10_000 });
  await nodeCard.click();
  await expect(page.getByTestId('s2-node-drawer')).toBeVisible({ timeout: 10_000 });
}

async function openGovernanceView(page: Page, navTestId: 'nav-agent' | 'nav-gates') {
  const toggle = page.getByTestId('s2-nav-governance-toggle');
  await expect(toggle).toBeVisible({ timeout: 10_000 });
  if ((await toggle.getAttribute('aria-expanded')) !== 'true') {
    await toggle.click();
  }
  await page.getByTestId(navTestId).click();
}

async function insertRestrictedCommentDirect(
  buId: string,
  nodeId: string,
  visibilityGroup: string,
  authorUserId: string,
  authorRole: string,
  body: string,
): Promise<void> {
  const dbUrl = (process.env.TEST_DATABASE_URL || '').trim() || DEFAULT_TEST_DB_URL;
  const pg = new Client({ connectionString: dbUrl });
  await pg.connect();
  try {
    const schemaRes = await pg.query<{ nspname: string }>(
      `SELECT nspname FROM pg_namespace WHERE nspname LIKE 'uat_p2_e2e_%' ORDER BY nspname DESC`,
    );
    let targetSchema = '';
    for (const row of schemaRes.rows) {
      const check = await pg.query(
        `SELECT 1 FROM "${row.nspname}".decision_nodes_projection WHERE bu_id = $1 AND node_id = $2 LIMIT 1`,
        [buId, nodeId],
      );
      if ((check.rowCount ?? 0) > 0) {
        targetSchema = row.nspname;
        break;
      }
    }
    if (!targetSchema) {
      throw new Error(`unable to locate test schema containing node ${nodeId}`);
    }
    await pg.query(
      `INSERT INTO "${targetSchema}".decision_node_comments (
        comment_id, bu_id, node_id, visibility_group, author_user_id, author_role, body, created_at
      ) VALUES ($1, $2, $3, $4, $5, $6, $7, NOW())`,
      [`cmt-${crypto.randomUUID()}`, buId, nodeId, visibilityGroup, authorUserId, authorRole, body],
    );
  } finally {
    await pg.end();
  }
}

test.beforeAll(async () => {
  env = await startTestEnvironment({
    schemaPrefix: 'uat_p2_e2e',
    binaryPrefix: 'uat-p2-api-server',
    seeds: [
      {
        buId: 'bu-alpha',
        title: 'ALPHA-UATP2-SEED-101',
        summary: 'Alpha baseline structural specification for UAT P2 verification',
        visibilityGroup: 'grp-alpha-core',
        rules: ['Concrete compressive strength 4000psi'],
        cornerCases: ['Diaphragm wall corner waterproof joint'],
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

// @bdd-scenario UATP2_S01_1
// AC-ASSERT: UATP2_S01_1 Revising a node from v1 to v2 in NodeDetailDrawer and clicking s2-drawer-history-toggle expands s2-drawer-history-panel showing v1 and v2 items and field-level old/new diff inside s2-revision-diff-2
test('UATP2_S01_1_NodeRevisionHistoryAndFieldLevelDiff', async ({ page }) => {
  if (!env) throw new Error('test environment not initialized');
  recordDataSource(
    'UATP2_S01_1',
    'uat-p2-diff-attachments.spec.ts::UATP2_S01_1_NodeRevisionHistoryAndFieldLevelDiff',
    'Playwright Chromium against real Go cmd/server + PostgreSQL 16 + React Vite SPA',
  );

  const consoleErrors: string[] = [];
  const pageErrors: string[] = [];
  page.on('console', (msg) => {
    if (msg.type() === 'error') consoleErrors.push(msg.text());
  });
  page.on('pageerror', (err) => pageErrors.push(err.message));

  const builderToken = await devLoginApi(env.apiBaseUrl, 'dev.builder@example.com');
  const { nodeId } = await createNodeViaApi(env.apiBaseUrl, builderToken, {
    buId: 'bu-alpha',
    title: '連續壁結構配筋規格 v1',
    summary: '連續壁深度 28m 原始摘要 v1',
    visibilityGroup: 'grp-alpha-core',
    rules: ['主筋採用 SD420W #8 鋼筋', '保護層厚度 7.5cm'],
    cornerCases: ['轉角接頭止水鋼板檢核'],
  });

  await loginAs(page, 'dev.builder@example.com', 'Alex (Alpha Builder)');
  await openNodeDrawerFromMap(page, nodeId);

  // Revise v1 -> v2 via UI
  await page.getByTestId('s2-node-drawer-revise-btn').click();
  await page.locator('#s2-drawer-edit-title').fill('連續壁結構配筋規格 v2');
  await page.locator('#s2-drawer-edit-summary').fill('連續壁深度調整為 32m 修訂摘要 v2');
  await page
    .locator('#s2-drawer-edit-rules')
    .fill('主筋採用 SD420W #8 鋼筋\n保護層厚度 10cm\n新增超音波孔壁檢測');
  await page.getByTestId('s2-node-drawer-save-btn').click();

  await expect(page.getByTestId('s2-node-drawer')).toContainText('第 2 版', { timeout: 10_000 });

  // Open revision history & field-level diff
  await page.getByTestId('s2-drawer-history-toggle').click();
  const historyPanel = page.getByTestId('s2-drawer-history-panel');
  await expect(historyPanel).toBeVisible({ timeout: 10_000 });
  await expect(historyPanel).toContainText('v1');
  await expect(historyPanel).toContainText('v2');
  await expect(historyPanel).toContainText('usr-alpha-builder');

  const diffV2 = page.getByTestId('s2-revision-diff-2');
  await expect(diffV2).toBeVisible({ timeout: 10_000 });
  await expect(diffV2).toContainText('連續壁深度 28m 原始摘要 v1');
  await expect(diffV2).toContainText('連續壁深度調整為 32m 修訂摘要 v2');
  await expect(diffV2).toContainText('保護層厚度 7.5cm');
  await expect(diffV2).toContainText('保護層厚度 10cm');
  await expect(diffV2).toContainText('新增超音波孔壁檢測');

  expect(consoleErrors).toEqual([]);
  expect(pageErrors).toEqual([]);
});

// @bdd-scenario UATP2_S01_2
// AC-ASSERT: UATP2_S01_2 Calling GET .../revisions across BUs (beta.builder@example.com) or without restricted visibility_group (dev.builder@example.com on grp-exec node) returns HTTP 403 while authorized owner receives HTTP 200
test('UATP2_S01_2_RevisionHistoryBuAndGroupAclIsolation', async ({ request }) => {
  if (!env) throw new Error('test environment not initialized');
  recordDataSource(
    'UATP2_S01_2',
    'uat-p2-diff-attachments.spec.ts::UATP2_S01_2_RevisionHistoryBuAndGroupAclIsolation',
    'Playwright APIRequestContext against real Go cmd/server + PostgreSQL 16',
  );

  const builderToken = await devLoginApi(env.apiBaseUrl, 'dev.builder@example.com');
  const betaToken = await devLoginApi(env.apiBaseUrl, 'beta.builder@example.com');
  const ownerToken = await devLoginApi(env.apiBaseUrl, 'uria.buowner@example.com');

  const alphaNode = await createNodeViaApi(env.apiBaseUrl, builderToken, {
    buId: 'bu-alpha',
    title: 'ALPHA-REV-ACL-NODE',
    summary: 'Standard alpha node for cross-BU ACL check',
    visibilityGroup: 'grp-alpha-core',
  });

  const execNode = await createNodeViaApi(env.apiBaseUrl, ownerToken, {
    buId: 'bu-alpha',
    title: 'ALPHA-EXEC-RESTRICTED-NODE',
    summary: 'Executive restricted node for group ACL check',
    visibilityGroup: 'grp-exec',
  });

  // Cross-BU user gets 403
  const crossBuRes = await request.get(
    `${env.apiBaseUrl}/api/v1/business-units/bu-alpha/decision-nodes/${alphaNode.nodeId}/revisions`,
    { headers: { Authorization: `Bearer ${betaToken}` } },
  );
  expect(crossBuRes.status()).toBe(403);

  // Same-BU user lacking grp-exec gets 403
  const missingGroupRes = await request.get(
    `${env.apiBaseUrl}/api/v1/business-units/bu-alpha/decision-nodes/${execNode.nodeId}/revisions`,
    { headers: { Authorization: `Bearer ${builderToken}` } },
  );
  expect(missingGroupRes.status()).toBe(403);

  // Authorized grp-exec user gets 200
  const ownerRes = await request.get(
    `${env.apiBaseUrl}/api/v1/business-units/bu-alpha/decision-nodes/${execNode.nodeId}/revisions`,
    { headers: { Authorization: `Bearer ${ownerToken}` } },
  );
  expect(ownerRes.status()).toBe(200);
  const ownerJson = (await ownerRes.json()) as { items?: Array<{ version: number }> };
  expect(ownerJson.items?.length).toBe(1);

  // Non-existent node returns 404
  const notFoundRes = await request.get(
    `${env.apiBaseUrl}/api/v1/business-units/bu-alpha/decision-nodes/node-nonexistent-999/revisions`,
    { headers: { Authorization: `Bearer ${builderToken}` } },
  );
  expect(notFoundRes.status()).toBe(404);
});

// @bdd-scenario UATP2_S02_1
// AC-ASSERT: UATP2_S02_1 Posting a discussion comment in NodeDetailDrawer and generating /goal handoff in AgentBridgeView renders ## Discussion Notes containing the comment body and author role in handoff-work-brief
test('UATP2_S02_1_HandoffPackageIncludesAuthorizedDiscussionNotes', async ({ page }) => {
  if (!env) throw new Error('test environment not initialized');
  recordDataSource(
    'UATP2_S02_1',
    'uat-p2-diff-attachments.spec.ts::UATP2_S02_1_HandoffPackageIncludesAuthorizedDiscussionNotes',
    'Playwright Chromium against real Go cmd/server + PostgreSQL 16 + React Vite SPA',
  );

  const consoleErrors: string[] = [];
  const pageErrors: string[] = [];
  page.on('console', (msg) => {
    if (msg.type() === 'error') consoleErrors.push(msg.text());
  });
  page.on('pageerror', (err) => pageErrors.push(err.message));

  const builderToken = await devLoginApi(env.apiBaseUrl, 'dev.builder@example.com');
  const { nodeId } = await createNodeViaApi(env.apiBaseUrl, builderToken, {
    buId: 'bu-alpha',
    title: 'HANDOFF-COMMENT-NODE',
    summary: 'Spec node with authorized discussion notes for /goal handoff',
    visibilityGroup: 'grp-alpha-core',
  });

  const commentText = '工地現場確認：B3F 柱筋搭接區需避開梁柱接頭核心區';

  await loginAs(page, 'dev.builder@example.com', 'Alex (Alpha Builder)');
  await openNodeDrawerFromMap(page, nodeId);

  await page.getByTestId('s2-node-comment-input').fill(commentText);
  await page.getByTestId('s2-node-comment-submit').click();
  await expect(page.getByTestId('s2-node-comment-list')).toContainText(commentText, {
    timeout: 10_000,
  });
  await page.getByTestId('s2-node-drawer-close').click();

  await openGovernanceView(page, 'nav-agent');
  await expect(page.getByTestId('handoff-node-select')).toBeVisible({ timeout: 10_000 });
  await page.getByTestId('handoff-node-select').selectOption(nodeId);
  await page.getByTestId('generate-handoff-btn').click();

  const workBrief = page.getByTestId('handoff-work-brief');
  await expect(workBrief).toBeVisible({ timeout: 10_000 });
  await expect(workBrief).toContainText('## Discussion Notes');
  await expect(workBrief).toContainText('[builder] usr-alpha-builder');
  await expect(workBrief).toContainText(commentText);

  expect(consoleErrors).toEqual([]);
  expect(pageErrors).toEqual([]);
});

// @bdd-scenario UATP2_S02_2
// AC-ASSERT: UATP2_S02_2 A node with zero comments produces /goal handoff without ## Discussion Notes, and a grp-exec restricted comment never leaks into a grp-alpha-core-only user's handoff-work-brief
test('UATP2_S02_2_HandoffNoCommentsCompatAndGroupAclIsolation', async ({ page }) => {
  if (!env) throw new Error('test environment not initialized');
  recordDataSource(
    'UATP2_S02_2',
    'uat-p2-diff-attachments.spec.ts::UATP2_S02_2_HandoffNoCommentsCompatAndGroupAclIsolation',
    'Playwright Chromium against real Go cmd/server + PostgreSQL 16 + React Vite SPA',
  );

  const consoleErrors: string[] = [];
  const pageErrors: string[] = [];
  page.on('console', (msg) => {
    if (msg.type() === 'error') consoleErrors.push(msg.text());
  });
  page.on('pageerror', (err) => pageErrors.push(err.message));

  const builderToken = await devLoginApi(env.apiBaseUrl, 'dev.builder@example.com');
  const cleanNode = await createNodeViaApi(env.apiBaseUrl, builderToken, {
    buId: 'bu-alpha',
    title: 'HANDOFF-CLEAN-NOCOMMENT-NODE',
    summary: 'Spec node without comments to verify backward compatibility',
    visibilityGroup: 'grp-alpha-core',
  });

  const aclNode = await createNodeViaApi(env.apiBaseUrl, builderToken, {
    buId: 'bu-alpha',
    title: 'HANDOFF-ACL-FILTERED-NODE',
    summary: 'Node holding a restricted grp-exec comment',
    visibilityGroup: 'grp-alpha-core',
  });
  const execSecretComment = 'EXEC-CONFIDENTIAL-RESERVE-PRICE-980M';
  await insertRestrictedCommentDirect(
    'bu-alpha',
    aclNode.nodeId,
    'grp-exec',
    'usr-uria-owner',
    'bu_owner',
    execSecretComment,
  );

  // 1. Builder (only grp-alpha-core, no grp-exec) sees neither ## Discussion Notes on cleanNode nor execSecretComment on aclNode
  await loginAs(page, 'dev.builder@example.com', 'Alex (Alpha Builder)');
  await openGovernanceView(page, 'nav-agent');

  await page.getByTestId('handoff-node-select').selectOption(cleanNode.nodeId);
  await page.getByTestId('generate-handoff-btn').click();
  const workBrief = page.getByTestId('handoff-work-brief');
  await expect(workBrief).toBeVisible({ timeout: 10_000 });
  const cleanText = await workBrief.innerText();
  expect(cleanText).not.toContain('## Discussion Notes');
  expect(cleanText).not.toContain('discussion_notes');

  await page.getByTestId('handoff-node-select').selectOption(aclNode.nodeId);
  await page.getByTestId('generate-handoff-btn').click();
  await expect(workBrief).toBeVisible({ timeout: 10_000 });
  const filteredText = await workBrief.innerText();
  expect(filteredText).not.toContain(execSecretComment);
  expect(filteredText).not.toContain('## Discussion Notes');

  // 2. Uria (who has grp-exec) DOES see the grp-exec comment in /goal handoff
  await page.getByTestId('logout-btn').click();
  await loginAs(page, 'uria.buowner@example.com', 'Uria (BU Owner)');
  await openGovernanceView(page, 'nav-agent');
  await page.getByTestId('handoff-node-select').selectOption(aclNode.nodeId);
  await page.getByTestId('generate-handoff-btn').click();
  await expect(page.getByTestId('handoff-work-brief')).toContainText(execSecretComment, {
    timeout: 10_000,
  });

  expect(consoleErrors).toEqual([]);
  expect(pageErrors).toEqual([]);
});

// @bdd-scenario UATP2_S03_1
// AC-ASSERT: UATP2_S03_1 Uploading a .pdf drawing with Rev.B in NodeDetailDrawer computes SHA-256 via Web Crypto, persists across reload, and selecting it in gate1-attachment-select fills spec_manifest and opens Gate1
test('UATP2_S03_1_AttachmentSha256UploadAndGate1AutoBind', async ({ page }) => {
  if (!env) throw new Error('test environment not initialized');
  recordDataSource(
    'UATP2_S03_1',
    'uat-p2-diff-attachments.spec.ts::UATP2_S03_1_AttachmentSha256UploadAndGate1AutoBind',
    'Playwright Chromium against real Go cmd/server + PostgreSQL 16 + React Vite SPA',
  );

  const consoleErrors: string[] = [];
  const pageErrors: string[] = [];
  page.on('console', (msg) => {
    if (msg.type() === 'error') consoleErrors.push(msg.text());
  });
  page.on('pageerror', (err) => pageErrors.push(err.message));

  const builderToken = await devLoginApi(env.apiBaseUrl, 'dev.builder@example.com');
  const { nodeId } = await createNodeViaApi(env.apiBaseUrl, builderToken, {
    buId: 'bu-alpha',
    title: 'ATTACHMENT-GATE1-NODE',
    summary: 'Structural drawing attachment binding node for Gate1',
    visibilityGroup: 'grp-alpha-core',
  });

  const pdfPayload = Buffer.from('%PDF-1.4\n%UAT-P2-FOUNDATION-SHOP-DRAWING-S102\n', 'utf-8');
  const expectedSha256 = `sha256:${crypto.createHash('sha256').update(pdfPayload).digest('hex')}`;

  await loginAs(page, 'dev.builder@example.com', 'Alex (Alpha Builder)');
  await openNodeDrawerFromMap(page, nodeId);

  const attSection = page.getByTestId('s2-drawer-attachments-section');
  await expect(attSection).toBeVisible({ timeout: 10_000 });

  await page.getByTestId('s2-attachment-file-input').setInputFiles({
    name: 'foundation-s102.pdf',
    mimeType: 'application/pdf',
    buffer: pdfPayload,
  });
  await page.getByTestId('s2-attachment-rev-input').fill('Rev.B');
  await page.getByTestId('s2-attachment-submit-btn').click();

  await expect(attSection).toContainText('foundation-s102.pdf', { timeout: 10_000 });
  await expect(attSection).toContainText('Rev.B');
  await expect(attSection).toContainText(expectedSha256);

  // Reload to verify PostgreSQL persistence
  await page.reload({ waitUntil: 'domcontentloaded' });
  await expect(page.getByTestId('s2-workspace-shell')).toBeVisible({ timeout: 10_000 });
  await openNodeDrawerFromMap(page, nodeId);
  await expect(page.getByTestId('s2-drawer-attachments-section')).toContainText(expectedSha256, {
    timeout: 10_000,
  });
  await page.getByTestId('s2-node-drawer-close').click();

  // Navigate to Gate1 and one-click bind attachment SHA-256 into spec_manifest
  await openGovernanceView(page, 'nav-gates');
  await page.getByTestId('gate-id-select').selectOption('Gate1');
  await page.getByTestId('gate-target-node-select').selectOption(nodeId);

  const attSelect = page.getByTestId('gate1-attachment-select');
  await expect(attSelect).toBeVisible({ timeout: 10_000 });
  await attSelect.selectOption(expectedSha256);

  await expect(page.getByTestId('gate-field-spec_manifest')).toHaveValue(expectedSha256);
  await page
    .getByTestId('gate-field-base_commit')
    .fill('deadbeefdeadbeefdeadbeefdeadbeefdeadbeef');

  const openGateResPromise = page.waitForResponse(
    (res) =>
      res.url().endsWith('/api/v1/business-units/bu-alpha/gates') &&
      res.request().method() === 'POST',
  );
  await page.getByTestId('open-gate-btn').click();
  const openGateRes = await openGateResPromise;
  expect(openGateRes.status()).toBe(201);
  const createdGate = (await openGateRes.json()) as { gate_decision_id: string };

  await expect(page.getByTestId(`gate-card-${createdGate.gate_decision_id}`)).toContainText(
    expectedSha256,
    { timeout: 10_000 },
  );

  expect(consoleErrors).toEqual([]);
  expect(pageErrors).toEqual([]);
});

// @bdd-scenario UATP2_S03_2
// AC-ASSERT: UATP2_S03_2 Invalid sha256_digest or disallowed extension (.exe) returns HTTP 400; audit.viewer hides s2-attachment-submit-btn in NodeDetailDrawer and receives HTTP 403 on POST .../attachments; cross-BU requests return HTTP 403
test('UATP2_S03_2_AttachmentValidationAndReadonlyBoundary', async ({ page, request }) => {
  if (!env) throw new Error('test environment not initialized');
  recordDataSource(
    'UATP2_S03_2',
    'uat-p2-diff-attachments.spec.ts::UATP2_S03_2_AttachmentValidationAndReadonlyBoundary',
    'Playwright Chromium + APIRequestContext against real Go cmd/server + PostgreSQL 16 + React Vite SPA',
  );

  const consoleErrors: string[] = [];
  const pageErrors: string[] = [];
  page.on('console', (msg) => {
    if (msg.type() === 'error') consoleErrors.push(msg.text());
  });
  page.on('pageerror', (err) => pageErrors.push(err.message));

  const builderToken = await devLoginApi(env.apiBaseUrl, 'dev.builder@example.com');
  const betaToken = await devLoginApi(env.apiBaseUrl, 'beta.builder@example.com');
  const auditorToken = await devLoginApi(env.apiBaseUrl, 'audit.viewer@example.com');

  const { nodeId } = await createNodeViaApi(env.apiBaseUrl, builderToken, {
    buId: 'bu-alpha',
    title: 'ATTACHMENT-VALIDATION-NODE',
    summary: 'Node for attachment validation and RBAC checks',
    visibilityGroup: 'grp-alpha-core',
  });

  const attUrl = `${env.apiBaseUrl}/api/v1/business-units/bu-alpha/decision-nodes/${nodeId}/attachments`;
  const validSha = `sha256:${'b'.repeat(64)}`;

  // Invalid sha256_digest -> 400
  const badDigestRes = await request.post(attUrl, {
    headers: { Authorization: `Bearer ${builderToken}` },
    data: {
      file_name: 'plan.pdf',
      doc_revision: 'Rev.A',
      sha256_digest: 'md5:not-valid',
      mime_type: 'application/pdf',
      size_bytes: 128,
    },
  });
  expect(badDigestRes.status()).toBe(400);

  // Disallowed extension (.exe) -> 400
  const badExtRes = await request.post(attUrl, {
    headers: { Authorization: `Bearer ${builderToken}` },
    data: {
      file_name: 'payload.exe',
      doc_revision: 'Rev.A',
      sha256_digest: validSha,
      mime_type: 'application/octet-stream',
      size_bytes: 128,
    },
  });
  expect(badExtRes.status()).toBe(400);

  // Path separator in file_name -> 400
  const badPathRes = await request.post(attUrl, {
    headers: { Authorization: `Bearer ${builderToken}` },
    data: {
      file_name: '../escape.pdf',
      doc_revision: 'Rev.A',
      sha256_digest: validSha,
      mime_type: 'application/pdf',
      size_bytes: 128,
    },
  });
  expect(badPathRes.status()).toBe(400);

  // Cross-BU GET & POST -> 403
  const crossBuGet = await request.get(attUrl, {
    headers: { Authorization: `Bearer ${betaToken}` },
  });
  expect(crossBuGet.status()).toBe(403);

  const crossBuPost = await request.post(attUrl, {
    headers: { Authorization: `Bearer ${betaToken}` },
    data: {
      file_name: 'plan.pdf',
      doc_revision: 'Rev.A',
      sha256_digest: validSha,
      mime_type: 'application/pdf',
      size_bytes: 128,
    },
  });
  expect(crossBuPost.status()).toBe(403);

  // Read-only auditor POST -> 403
  const auditorPost = await request.post(attUrl, {
    headers: { Authorization: `Bearer ${auditorToken}` },
    data: {
      file_name: 'plan.pdf',
      doc_revision: 'Rev.A',
      sha256_digest: validSha,
      mime_type: 'application/pdf',
      size_bytes: 128,
    },
  });
  expect(auditorPost.status()).toBe(403);

  // UI check: auditor does not see upload form or submit button in NodeDetailDrawer
  await loginAs(page, 'audit.viewer@example.com', 'Riley (Auditor)');
  await openNodeDrawerFromMap(page, nodeId);
  await expect(page.getByTestId('s2-drawer-attachments-section')).toBeVisible({ timeout: 10_000 });
  await expect(page.getByTestId('s2-attachment-submit-btn')).toHaveCount(0);
  await expect(page.getByTestId('s2-attachment-file-input')).toHaveCount(0);

  expect(consoleErrors).toEqual([]);
  expect(pageErrors).toEqual([]);
});
