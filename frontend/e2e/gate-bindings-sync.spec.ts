import { test, expect, type Page } from '@playwright/test';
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
    schemaPrefix: 'gate_bindings_sync_e2e',
    binaryPrefix: 'gate-bindings-sync-server',
    seeds: [
      {
        buId: 'bu-alpha',
        title: 'ALPHA-GATE-SYNC-SEED-101',
        summary: 'Seed decision node for GateInboxView bidirectional bindings sync regression test',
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

test('GateInboxView_StructuredFieldsAndAdvancedJsonSyncWithoutOverwritingOverride', async ({
  page,
}) => {
  if (!env) throw new Error('test environment not initialized');

  const consoleErrors: string[] = [];
  const pageErrors: string[] = [];
  page.on('console', (msg) => {
    if (msg.type() === 'error') consoleErrors.push(msg.text());
  });
  page.on('pageerror', (err) => pageErrors.push(err.message));

  await loginAs(page, 'dev.builder@example.com', 'Alex (Alpha Builder)');
  await openGovernanceGates(page);

  await page.getByTestId('gate-id-select').selectOption('promise_change');
  await page.getByTestId('gate-field-promise_version_digest').fill(`sha256:${'a'.repeat(64)}`);
  await page.getByTestId('gate-field-impact_graph_digest').fill(`sha256:${'b'.repeat(64)}`);
  await page.getByTestId('gate-field-why_context_snapshot').fill(`sha256:${'c'.repeat(64)}`);
  await page.getByTestId('gate-field-contract_amount').fill('500000000');
  await page.getByTestId('gate-field-margin_pct').fill('9.5%');
  await page.getByTestId('gate-field-schedule_days').fill('18個月');
  await page.getByTestId('gate-field-change_order_amount').fill('25000000');

  // Expand advanced JSON and override change_order_amount + add an extra custom key
  await page.getByTestId('gate-bindings-json-toggle').locator('summary').click();
  const jsonInput = page.getByTestId('gate-bindings-input');
  await expect(jsonInput).toBeVisible({ timeout: 5_000 });

  const initialJson = JSON.parse(await jsonInput.inputValue()) as Record<string, unknown>;
  expect(initialJson.change_order_amount).toBe('25000000');
  expect(initialJson.schedule_days).toBe('18個月');

  initialJson.change_order_amount = '30000000';
  initialJson.custom_override_tag = 'exec-approved';
  await jsonInput.fill(JSON.stringify(initialJson, null, 2));

  // Structured input must immediately sync from the valid JSON override
  await expect(page.getByTestId('gate-field-change_order_amount')).toHaveValue('30000000');

  // Now edit another structured field: schedule_days -> "19個月"
  await page.getByTestId('gate-field-schedule_days').fill('19個月');

  // Must NOT revert change_order_amount back to 25000000 or drop custom_override_tag
  await expect(page.getByTestId('gate-field-change_order_amount')).toHaveValue('30000000');
  const updatedJson = JSON.parse(await jsonInput.inputValue()) as Record<string, unknown>;
  expect(updatedJson.change_order_amount).toBe('30000000');
  expect(updatedJson.schedule_days).toBe('19個月');
  expect(updatedJson.custom_override_tag).toBe('exec-approved');

  const openResPromise = page.waitForResponse(
    (res) =>
      res.url().endsWith('/api/v1/business-units/bu-alpha/gates') &&
      res.request().method() === 'POST',
  );
  await page.getByTestId('open-gate-btn').click();
  const openRes = await openResPromise;
  expect(openRes.status()).toBe(201);

  const reqPayload = openRes.request().postDataJSON() as {
    bindings?: Record<string, unknown>;
  };
  expect(reqPayload.bindings?.change_order_amount).toBe('30000000');
  expect(reqPayload.bindings?.schedule_days).toBe('19個月');
  expect(reqPayload.bindings?.custom_override_tag).toBe('exec-approved');

  const created = (await openRes.json()) as {
    gate_decision_id: string;
    bindings: Record<string, unknown>;
  };
  expect(created.bindings.change_order_amount).toBe('30000000');
  expect(created.bindings.schedule_days).toBe('19個月');
  expect(created.bindings.custom_override_tag).toBe('exec-approved');

  const execSummary = page.getByTestId(`gate-exec-summary-${created.gate_decision_id}`);
  await expect(execSummary).toBeVisible({ timeout: 10_000 });
  await expect(execSummary).toContainText('30000000');
  await expect(execSummary).toContainText('19個月');

  expect(consoleErrors).toEqual([]);
  expect(pageErrors).toEqual([]);
});

test('GateInboxView_InvalidJsonLocksStructuredFieldsAndBlocksSubmissionWithoutReverting', async ({
  page,
}) => {
  if (!env) throw new Error('test environment not initialized');

  const consoleErrors: string[] = [];
  const pageErrors: string[] = [];
  page.on('console', (msg) => {
    if (msg.type() === 'error') consoleErrors.push(msg.text());
  });
  page.on('pageerror', (err) => pageErrors.push(err.message));

  let openGatePostCount = 0;
  page.on('request', (req) => {
    if (
      req.url().endsWith('/api/v1/business-units/bu-alpha/gates') &&
      req.method() === 'POST'
    ) {
      openGatePostCount += 1;
    }
  });

  await loginAs(page, 'dev.builder@example.com', 'Alex (Alpha Builder)');
  await openGovernanceGates(page);

  await page.getByTestId('gate-id-select').selectOption('promise_change');
  await page.getByTestId('gate-field-promise_version_digest').fill(`sha256:${'d'.repeat(64)}`);
  await page.getByTestId('gate-field-impact_graph_digest').fill(`sha256:${'e'.repeat(64)}`);
  await page.getByTestId('gate-field-why_context_snapshot').fill(`sha256:${'f'.repeat(64)}`);
  await page.getByTestId('gate-field-schedule_days').fill('18個月');
  await page.getByTestId('gate-field-change_order_amount').fill('25000000');

  // Expand advanced JSON and introduce invalid trailing-comma JSON with updated amount "30000000"
  await page.getByTestId('gate-bindings-json-toggle').locator('summary').click();
  const jsonInput = page.getByTestId('gate-bindings-input');
  await expect(jsonInput).toBeVisible({ timeout: 5_000 });

  const initialText = await jsonInput.inputValue();
  expect(initialText).toContain('"25000000"');

  const invalidJsonWithTrailingComma = initialText
    .replace('"25000000"', '"30000000"')
    .replace(/\n\}$/, ',\n}');
  await jsonInput.fill(invalidJsonWithTrailingComma);

  // Warning must appear, all structured fields must be locked, and raw draft "30000000" must remain intact
  const warning = page.getByTestId('gate-json-invalid-warning');
  await expect(warning).toBeVisible({ timeout: 5_000 });
  await expect(warning).toContainText(
    '進階 JSON 格式有誤，已鎖定結構化欄位以避免覆蓋您的 JSON 草稿；請先修正 JSON，或點擊下方按鈕還原',
  );
  await expect(page.getByTestId('gate-field-promise_version_digest')).toBeDisabled();
  await expect(page.getByTestId('gate-field-impact_graph_digest')).toBeDisabled();
  await expect(page.getByTestId('gate-field-why_context_snapshot')).toBeDisabled();
  await expect(page.getByTestId('gate-field-contract_amount')).toBeDisabled();
  await expect(page.getByTestId('gate-field-margin_pct')).toBeDisabled();
  await expect(page.getByTestId('gate-field-schedule_days')).toBeDisabled();
  await expect(page.getByTestId('gate-field-change_order_amount')).toBeDisabled();

  await expect(jsonInput).toHaveValue(invalidJsonWithTrailingComma);
  expect(await jsonInput.inputValue()).toContain('"30000000"');
  expect(await jsonInput.inputValue()).not.toContain('"25000000"');

  // Direct submission must be blocked by format validation without sending the old "25000000" amount
  await page.getByTestId('open-gate-btn').click();
  await expect(page.getByTestId('error-alert')).toBeVisible({ timeout: 5_000 });
  await expect(page.getByTestId('error-alert')).toContainText('Bindings 格式錯誤');
  expect(openGatePostCount).toBe(0);
  await expect(jsonInput).toHaveValue(invalidJsonWithTrailingComma);

  // Explicit reset restores bindingsText from structuredValues and unlocks structured fields
  await page.getByTestId('gate-json-reset-btn').click();
  await expect(warning).toBeHidden();
  await expect(page.getByTestId('gate-field-schedule_days')).toBeEnabled();
  await expect(page.getByTestId('gate-field-change_order_amount')).toBeEnabled();
  const restoredJson = JSON.parse(await jsonInput.inputValue()) as Record<string, unknown>;
  expect(restoredJson.change_order_amount).toBe('25000000');
  expect(restoredJson.schedule_days).toBe('18個月');

  expect(consoleErrors).toEqual([]);
  expect(pageErrors).toEqual([]);
});
