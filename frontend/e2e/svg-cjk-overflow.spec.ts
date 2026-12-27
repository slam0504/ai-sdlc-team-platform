import { test, expect, type Locator } from '@playwright/test';
import { startTestEnvironment, type TestEnvironment } from './helpers/test-server';

const LONG_CJK_TITLE_1 =
  '宏築營造｜信義區商辦新建工程 A 案（地下3層地上15層 SRC 結構）';
const LONG_CJK_TITLE_2 =
  '🏗️信義區商辦總部鋼構與連續壁安全施工規範標準總則（含機電整合）';

let env: TestEnvironment | null = null;
let baseUrl = '';

interface CardTextMeasurement {
  nodeTestId: string;
  titleAttrText: string;
  cardWidthAttr: number;
  cardRectRight: number;
  cardRectLeft: number;
  texts: Array<{
    content: string;
    clipPath: string | null;
    textAnchor: string | null;
    x: number;
    computedLength: number;
    rectLeft: number;
    rectRight: number;
  }>;
}

async function measureSvgCardTexts(
  svgLocator: Locator,
  nodeSelector: string,
  rectSelector: string,
): Promise<CardTextMeasurement[]> {
  return svgLocator.evaluate(
    (svg, { nodeSel, rectSel }) => {
      const nodes = Array.from(svg.querySelectorAll<SVGGElement>(nodeSel));
      return nodes.map((g) => {
        const rect = g.querySelector<SVGRectElement>(rectSel);
        if (!rect) {
          throw new Error(`Missing card rect in ${g.getAttribute('data-testid')}`);
        }
        const cardRect = rect.getBoundingClientRect();
        const cardWidthAttr = rect.width.baseVal.value;
        const titleEl = g.querySelector('title');
        const textEls = Array.from(g.querySelectorAll<SVGTextElement>('text'));

        return {
          nodeTestId: g.getAttribute('data-testid') || '',
          titleAttrText: titleEl?.textContent || '',
          cardWidthAttr,
          cardRectRight: cardRect.right,
          cardRectLeft: cardRect.left,
          texts: textEls.map((t) => {
            const tRect = t.getBoundingClientRect();
            const xVal = t.x.baseVal.numberOfItems > 0 ? t.x.baseVal.getItem(0).value : 0;
            return {
              content: t.textContent || '',
              clipPath: t.getAttribute('clip-path'),
              textAnchor: t.getAttribute('text-anchor'),
              x: xVal,
              computedLength: t.getComputedTextLength(),
              rectLeft: tRect.left,
              rectRight: tRect.right,
            };
          }),
        };
      });
    },
    { nodeSel: nodeSelector, rectSel: rectSelector },
  );
}

test.beforeAll(async () => {
  env = await startTestEnvironment({
    schemaPrefix: 'svg_cjk_overflow',
    binaryPrefix: 'svg-cjk-overflow-server',
    seeds: [
      {
        buId: 'bu-alpha',
        title: LONG_CJK_TITLE_1,
        summary: '長中文標題與全形符號在空間架構畫布與影響範圍圖表的文字防溢出回歸測試節點',
        visibilityGroup: 'grp-alpha-core',
        rules: ['地下室連續壁深度 32m 施工規範'],
        cornerCases: ['高水位地質止水灌漿處置'],
      },
      {
        buId: 'bu-alpha',
        title: LONG_CJK_TITLE_2,
        summary: '含 surrogate pair emoji 與全形括號的長中文節點標題測試',
        visibilityGroup: 'grp-alpha-core',
        rules: ['鋼構吊裝風速上限管制'],
        cornerCases: ['夜間施工噪音與震動監測'],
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

test('SVG_CJK_Overflow_WorkspaceMapAndMindmapStayWithinCardBounds', async ({ page }) => {
  if (!env) throw new Error('test environment not initialized');

  const consoleErrors: string[] = [];
  const pageErrors: string[] = [];
  page.on('console', (msg) => {
    if (msg.type() === 'error') consoleErrors.push(msg.text());
  });
  page.on('pageerror', (err) => pageErrors.push(err.message));

  await page.goto(baseUrl, { waitUntil: 'domcontentloaded' });
  await expect(page.getByTestId('login-email-input')).toBeVisible({ timeout: 10_000 });
  await page.getByTestId('login-email-input').fill('eason.seller@example.com');
  await page.getByTestId('login-submit-btn').click();
  await expect(page.getByTestId('s2-workspace-shell')).toBeVisible({ timeout: 10_000 });

  // 1. Verify WorkspaceMap SVG cards clip & truncate CJK text within card boundaries
  const wsSvg = page.getByTestId('s2-workspace-map-svg');
  await expect(wsSvg).toBeVisible({ timeout: 10_000 });

  const wsClipRect = wsSvg.locator('defs clipPath#s2-ws-card-clip rect');
  await expect(wsClipRect).toHaveCount(1);
  expect(await wsClipRect.getAttribute('width')).toBe('238');

  const wsCards = await measureSvgCardTexts(
    wsSvg,
    'g[data-testid^="s2-map-node-"]',
    'rect.s2-map-node-rect',
  );
  expect(wsCards.length).toBeGreaterThanOrEqual(2);

  for (const card of wsCards) {
    expect(card.titleAttrText.length).toBeGreaterThan(0);
    expect(card.texts.length).toBeGreaterThanOrEqual(2);
    for (const t of card.texts) {
      expect(t.clipPath).toBe('url(#s2-ws-card-clip)');
      expect(t.rectRight).toBeLessThanOrEqual(card.cardRectRight + 0.5);
      expect(t.rectLeft).toBeGreaterThanOrEqual(card.cardRectLeft - 0.5);
      if (t.textAnchor === 'end') {
        expect(t.x).toBeLessThanOrEqual(card.cardWidthAttr);
        expect(t.x - t.computedLength).toBeGreaterThanOrEqual(0);
      } else {
        expect(t.x + t.computedLength).toBeLessThanOrEqual(card.cardWidthAttr);
      }
    }
  }

  const wsLongTitleCard = wsCards.find((c) => c.titleAttrText.startsWith(LONG_CJK_TITLE_1));
  expect(wsLongTitleCard).toBeTruthy();
  expect(wsLongTitleCard!.texts[0].content.endsWith('…')).toBe(true);
  expect(wsLongTitleCard!.texts[0].content.length).toBeLessThan(LONG_CJK_TITLE_1.length);

  const wsSurrogateCard = wsCards.find((c) => c.titleAttrText.startsWith(LONG_CJK_TITLE_2));
  expect(wsSurrogateCard).toBeTruthy();
  expect(wsSurrogateCard!.texts[0].content.endsWith('…')).toBe(true);
  expect(() => encodeURIComponent(wsSurrogateCard!.texts[0].content)).not.toThrow();

  // 1b. Open NodeDetailDrawer for the long CJK title node and verify close button stays single-line
  await wsSvg.getByTestId(wsLongTitleCard!.nodeTestId).click();
  const drawer = page.getByTestId('s2-node-drawer');
  await expect(drawer).toBeVisible({ timeout: 10_000 });
  await expect(drawer.locator('.s2-drawer-title')).toContainText(LONG_CJK_TITLE_1, {
    timeout: 10_000,
  });

  const closeBtn = drawer.getByTestId('s2-node-drawer-close');
  await expect(closeBtn).toBeVisible({ timeout: 10_000 });
  const closeMeasure = await closeBtn.evaluate((btn) => {
    const style = window.getComputedStyle(btn);
    const rect = btn.getBoundingClientRect();
    const textNode = Array.from(btn.childNodes).find(
      (n) => n.nodeType === Node.TEXT_NODE && (n.textContent || '').trim().length > 0,
    );
    if (!textNode) {
      throw new Error('Missing text node in s2-node-drawer-close');
    }
    const range = document.createRange();
    range.selectNodeContents(textNode);
    return {
      whiteSpace: style.whiteSpace,
      flexShrink: style.flexShrink,
      height: rect.height,
      textClientRectsCount: range.getClientRects().length,
    };
  });
  expect(closeMeasure.whiteSpace).toBe('nowrap');
  expect(closeMeasure.flexShrink).toBe('0');
  expect(closeMeasure.height).toBeLessThanOrEqual(42);
  expect(closeMeasure.textClientRectsCount).toBe(1);

  const reviseBtn = drawer.getByTestId('s2-node-drawer-revise-btn');
  await expect(reviseBtn).toBeVisible({ timeout: 10_000 });
  const reviseMeasure = await reviseBtn.evaluate((btn) => {
    const style = window.getComputedStyle(btn);
    return {
      whiteSpace: style.whiteSpace,
      flexShrink: style.flexShrink,
    };
  });
  expect(reviseMeasure.whiteSpace).toBe('nowrap');
  expect(reviseMeasure.flexShrink).toBe('0');

  await closeBtn.click();
  await expect(drawer).toBeHidden({ timeout: 10_000 });

  // 2. Create a construction_epc Plan with a long CJK title to verify Mindmap SVG
  await page.getByTestId('s2-nav-new-plan').click();
  const domainSelect = page.getByTestId('s2-domain-pack-select');
  await expect(domainSelect).toBeVisible({ timeout: 10_000 });
  await domainSelect.selectOption('construction_epc');

  await page
    .getByTestId('s2-plan-prompt-input')
    .fill(`${LONG_CJK_TITLE_1}\n地下室連續壁開挖、鋼骨結構與機電整合規格釐清`);
  await page.getByTestId('s2-create-plan-btn').click();

  const bizCard = page.locator('[data-testid^="s2-question-card-"][data-layer="business"]').first();
  await expect(bizCard).toBeVisible({ timeout: 10_000 });
  const bizQId = (await bizCard.getAttribute('data-question-id')) || '';
  await page.getByTestId(`s2-q-opt-${bizQId}-turnkey_epc`).check();
  await page.getByTestId(`s2-q-submit-${bizQId}`).click();

  const prodCard = page.locator('[data-testid^="s2-question-card-"][data-layer="product"]').first();
  await expect(prodCard).toBeVisible({ timeout: 10_000 });
  const prodQId = (await prodCard.getAttribute('data-question-id')) || '';
  await page.getByTestId(`s2-q-opt-${prodQId}-permit_diaphragm`).check();
  await page.getByTestId(`s2-q-submit-${prodQId}`).click();

  const techCard = page
    .locator('[data-testid^="s2-question-card-"][data-layer="technical"]')
    .first();
  await expect(techCard).toBeVisible({ timeout: 10_000 });
  const techQId = (await techCard.getAttribute('data-question-id')) || '';
  await page.getByTestId(`s2-q-opt-${techQId}-bim_clash`).check();
  await page.getByTestId(`s2-q-submit-${techQId}`).click();

  await expect(page.getByTestId('s2-plan-status')).toHaveAttribute('data-status', 'ready', {
    timeout: 10_000,
  });

  const mindmapSvg = page.getByTestId('s2-impact-svg');
  await expect(mindmapSvg).toBeVisible({ timeout: 10_000 });

  const mmClipRect = mindmapSvg.locator('defs clipPath#s2-mindmap-card-clip rect');
  await expect(mmClipRect).toHaveCount(1);
  expect(await mmClipRect.getAttribute('width')).toBe('162');

  const mmCards = await measureSvgCardTexts(
    mindmapSvg,
    'g[data-testid^="s2-impact-node-"]',
    'rect',
  );
  expect(mmCards.length).toBeGreaterThanOrEqual(3);

  for (const card of mmCards) {
    expect(card.titleAttrText.length).toBeGreaterThan(0);
    expect(card.texts.length).toBe(2);
    for (const t of card.texts) {
      expect(t.clipPath).toBe('url(#s2-mindmap-card-clip)');
      expect(t.rectRight).toBeLessThanOrEqual(card.cardRectRight + 0.5);
      expect(t.rectLeft).toBeGreaterThanOrEqual(card.cardRectLeft - 0.5);
      expect(t.x + t.computedLength).toBeLessThanOrEqual(card.cardWidthAttr);
    }
  }

  const mmLongTitleCard = mmCards.find((c) => c.titleAttrText.includes(LONG_CJK_TITLE_1));
  expect(mmLongTitleCard).toBeTruthy();
  expect(mmLongTitleCard!.texts[0].content.endsWith('…')).toBe(true);
  expect(mmLongTitleCard!.texts[0].content.length).toBeLessThan(mmLongTitleCard!.titleAttrText.length);

  // Verify the 3 Mindmap column headings fit within SVG viewBox and do not overlap
  const headingCheck = await mindmapSvg.evaluate((svg) => {
    const svgRect = svg.getBoundingClientRect();
    const headings = ['New', 'Stale', 'Unchanged'].map((col) => {
      const el = svg.querySelector<SVGTextElement>(`[data-testid="s2-impact-col-heading-${col}"]`);
      if (!el) throw new Error(`Missing column heading ${col}`);
      const r = el.getBoundingClientRect();
      return {
        col,
        text: el.textContent || '',
        left: r.left,
        right: r.right,
        top: r.top,
        bottom: r.bottom,
      };
    });
    return {
      svgLeft: svgRect.left,
      svgRight: svgRect.right,
      svgTop: svgRect.top,
      svgBottom: svgRect.bottom,
      headings,
    };
  });

  expect(headingCheck.headings.map((h) => h.text)).toEqual([
    '新增項目 (New)',
    '受影響需重審 (Stale)',
    '既有脈絡 (Unchanged)',
  ]);
  for (const h of headingCheck.headings) {
    expect(h.left).toBeGreaterThanOrEqual(headingCheck.svgLeft - 0.5);
    expect(h.right).toBeLessThanOrEqual(headingCheck.svgRight + 0.5);
    expect(h.top).toBeGreaterThanOrEqual(headingCheck.svgTop - 0.5);
    expect(h.bottom).toBeLessThanOrEqual(headingCheck.svgBottom + 0.5);
  }
  expect(headingCheck.headings[0].right).toBeLessThanOrEqual(headingCheck.headings[1].left + 0.5);
  expect(headingCheck.headings[1].right).toBeLessThanOrEqual(headingCheck.headings[2].left + 0.5);

  expect(consoleErrors).toEqual([]);
  expect(pageErrors).toEqual([]);
});
