import { expect, test, type Page, type Route } from '@playwright/test';
import fs from 'node:fs/promises';
import http from 'node:http';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

const __filename = fileURLToPath(import.meta.url);
const __dirname = path.dirname(__filename);
const distDir = path.resolve(__dirname, '../dist');

const MIME_TYPES: Record<string, string> = {
  '.html': 'text/html; charset=utf-8',
  '.js': 'application/javascript; charset=utf-8',
  '.css': 'text/css; charset=utf-8',
  '.svg': 'image/svg+xml',
  '.json': 'application/json; charset=utf-8',
  '.png': 'image/png',
  '.ico': 'image/x-icon',
};

const LEGACY_BRAND_REGEX = /AI-SDLC 團隊協作控制面|Stage 1 MVP|AllWill/;

const MOCK_USER = {
  user_id: 'usr-ghostlink-builder',
  email: 'dev.builder@example.com',
  display_name: 'GhostLink Builder',
  roles: ['builder'],
  bu_ids: ['bu-core'],
  groups: ['core'],
};

const MOCK_BU = {
  bu_id: 'bu-core',
  name: 'Core Neural Sync',
  description: 'GhostLink primary business unit',
  visibility_group: 'core',
  created_at: '2026-01-01T00:00:00Z',
};

const MOCK_OVERVIEW = {
  bu_id: 'bu-core',
  visibility_group: 'core',
  blocks: {
    seller: {
      node_count: 1,
      active_count: 0,
      proposed_count: 1,
      stale_count: 0,
      pending_gates: 0,
    },
    builder: {
      node_count: 1,
      active_count: 1,
      proposed_count: 0,
      stale_count: 0,
      pending_gates: 0,
    },
    operations: {
      report_count: 0,
      open_feedback_count: 0,
      planned_feedback_count: 0,
      latest_report_title: '',
    },
  },
  map: {
    nodes: [
      {
        node_id: 'node-seller-promise',
        node_type: 'promise',
        title: '企業級神經同步 SLA 承諾（99.95% 可用性）',
        summary: '對核心企業客戶承諾高可用性與即時跨團隊決策同步。',
        lifecycle_state: 'Proposed',
        block: 'seller',
        version: 1,
        active_paying_customers: 3,
        visibility_group: 'core',
      },
      {
        node_id: 'node-builder-spec',
        node_type: 'spec',
        title: 'GhostLink 電光青狀態通道與邊界裁切實作規格',
        summary: '實作雙區即時同步與決策節點空間畫布渲染契約。',
        lifecycle_state: 'Active',
        block: 'builder',
        version: 2,
        active_paying_customers: 3,
        visibility_group: 'core',
      },
    ],
    edges: [
      {
        edge_id: 'edge-builder-supports-seller',
        source_node_id: 'node-builder-spec',
        target_node_id: 'node-seller-promise',
        edge_type: 'supports',
      },
    ],
  },
  plans_summary: {
    total: 0,
    clarifying: 0,
    ready: 0,
    applied: 0,
    pending_questions: 0,
    pending_gates: 0,
    items: [],
  },
  to_answer: {
    pending_questions: [],
    pending_gates: [],
  },
};

function createDistServer(): http.Server {
  return http.createServer(async (req, res) => {
    try {
      const reqUrl = new URL(req.url || '/', 'http://127.0.0.1');
      const rawPath = decodeURIComponent(reqUrl.pathname);
      const safeRelPath = rawPath === '/' ? 'index.html' : rawPath.replace(/^\/+/, '');
      let filePath = path.resolve(distDir, safeRelPath);

      if (!filePath.startsWith(distDir + path.sep) && filePath !== distDir) {
        res.writeHead(403, { 'Content-Type': 'text/plain; charset=utf-8' });
        res.end('Forbidden');
        return;
      }

      let data: Buffer;
      try {
        const stat = await fs.stat(filePath);
        if (stat.isDirectory()) {
          filePath = path.join(filePath, 'index.html');
        }
        data = await fs.readFile(filePath);
      } catch {
        // SPA fallback for routes without a static file extension.
        if (path.extname(filePath)) {
          res.writeHead(404, { 'Content-Type': 'text/plain; charset=utf-8' });
          res.end('Not Found');
          return;
        }
        filePath = path.join(distDir, 'index.html');
        data = await fs.readFile(filePath);
      }

      const ext = path.extname(filePath).toLowerCase();
      res.writeHead(200, {
        'Content-Type': MIME_TYPES[ext] || 'application/octet-stream',
      });
      res.end(data);
    } catch (err) {
      res.writeHead(500, { 'Content-Type': 'text/plain; charset=utf-8' });
      res.end(err instanceof Error ? err.message : 'Internal Server Error');
    }
  });
}

function attachErrorCollectors(page: Page): { consoleErrors: string[]; pageErrors: string[] } {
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
  return { consoleErrors, pageErrors };
}

async function jsonFulfill(route: Route, status: number, body: unknown): Promise<void> {
  await route.fulfill({
    status,
    contentType: 'application/json; charset=utf-8',
    body: JSON.stringify(body),
  });
}

async function installApiMocks(page: Page, mode: 'unauthenticated' | 'authenticated'): Promise<void> {
  await page.route('**/api/**', async (route) => {
    const url = new URL(route.request().url());
    const pathname = url.pathname;
    const method = route.request().method();

    if (pathname === '/api/v1/me' || pathname === '/api/v1/auth/me') {
      if (mode === 'unauthenticated') {
        await jsonFulfill(route, 401, {
          status: 401,
          title: 'Unauthorized',
          detail: 'Authentication required',
        });
        return;
      }
      await jsonFulfill(route, 200, MOCK_USER);
      return;
    }

    if (pathname === '/api/v1/auth/dev-login' && method === 'POST') {
      await jsonFulfill(route, 200, {
        access_token: 'mock-ghostlink-jwt',
        token_type: 'Bearer',
        expires_at: '2099-01-01T00:00:00Z',
        user: MOCK_USER,
      });
      return;
    }

    if (pathname === '/api/v1/business-units') {
      await jsonFulfill(route, 200, { items: [MOCK_BU] });
      return;
    }

    if (pathname === '/api/v1/business-units/bu-core/workspace/overview') {
      await jsonFulfill(route, 200, MOCK_OVERVIEW);
      return;
    }

    if (pathname === '/api/v1/business-units/bu-core/plans') {
      await jsonFulfill(route, 200, { items: [] });
      return;
    }

    if (pathname === '/api/v1/business-units/bu-core/ops/feedback') {
      await jsonFulfill(route, 200, { bu_id: 'bu-core', reports: [] });
      return;
    }

    if (
      pathname === '/api/v1/business-units/bu-core/decision-nodes' ||
      pathname === '/api/v1/business-units/bu-core/impact-edges' ||
      pathname === '/api/v1/business-units/bu-core/gates' ||
      pathname === '/api/v1/business-units/bu-core/gates/inline'
    ) {
      await jsonFulfill(route, 200, { items: [] });
      return;
    }

    await jsonFulfill(route, 200, {});
  });
}

test.describe('GhostLink Rebrand E2E Verification', () => {
  let server: http.Server;
  let baseUrl = '';

  test.beforeAll(async () => {
    server = createDistServer();
    await new Promise<void>((resolve, reject) => {
      server.once('error', reject);
      server.listen(0, '127.0.0.1', () => resolve());
    });
    const addr = server.address();
    if (!addr || typeof addr === 'string') {
      throw new Error('Failed to bind local dist test server');
    }
    baseUrl = `http://127.0.0.1:${addr.port}`;
  });

  test.afterAll(async () => {
    if (server) {
      await new Promise<void>((resolve) => server.close(() => resolve()));
    }
  });

  test('unauthenticated login page renders GhostLink dark cyber branding, valid SVG favicon, and reduced-motion support', async ({
    page,
  }) => {
    const { consoleErrors, pageErrors } = attachErrorCollectors(page);
    await installApiMocks(page, 'unauthenticated');

    const faviconResponse = await page.request.get(`${baseUrl}/favicon.svg`);
    expect(faviconResponse.status()).toBe(200);
    expect(faviconResponse.headers()['content-type']).toContain('image/svg+xml');
    const faviconSvg = await faviconResponse.text();
    expect(faviconSvg).toContain('<svg');
    expect(faviconSvg).toContain('</svg>');

    await page.goto(baseUrl, { waitUntil: 'networkidle' });

    await expect(page).toHaveTitle(/GhostLink/);

    const loginShell = page.locator('.login-shell');
    await expect(loginShell).toBeVisible();
    await expect(loginShell.getByText('GhostLink', { exact: true })).toBeVisible();
    await expect(loginShell.getByText(/神經網路協作節點/)).toBeVisible();

    const logo = loginShell.locator('[data-testid="ghostlink-logo"]');
    await expect(logo).toBeVisible();
    const logoTag = await logo.evaluate((el) => el.tagName.toLowerCase());
    expect(logoTag).toBe('svg');
    const logoBox = await logo.boundingBox();
    expect(logoBox).not.toBeNull();
    expect(logoBox!.width).toBeGreaterThanOrEqual(40);
    expect(logoBox!.height).toBeGreaterThanOrEqual(40);

    await expect(page.getByTestId('google-oauth-btn')).toBeVisible();
    await expect(page.getByTestId('login-email-input')).toBeVisible();
    await expect(page.getByTestId('login-submit-btn')).toBeVisible();

    const loginColors = await page.evaluate(() => {
      const shell = document.querySelector('.login-shell');
      const submit = document.querySelector('[data-testid="login-submit-btn"]');
      if (!shell || !submit) return null;
      return {
        shellBg: getComputedStyle(shell).backgroundColor,
        submitBg: getComputedStyle(submit).backgroundColor,
        submitColor: getComputedStyle(submit).color,
      };
    });
    expect(loginColors).not.toBeNull();
    expect(loginColors!.shellBg).toBe('rgb(10, 14, 23)');
    expect(loginColors!.submitBg).toBe('rgb(6, 182, 212)');
    expect(loginColors!.submitColor).toBe('rgb(4, 17, 24)');

    const bodyText = await page.evaluate(() => document.body.innerText);
    expect(bodyText).not.toMatch(LEGACY_BRAND_REGEX);

    const initialAnimations = await page.evaluate(() => {
      const logoEl = document.querySelector('.login-shell [data-testid="ghostlink-logo"]');
      const cardEl = document.querySelector('.login-shell .login-card');
      return {
        logoAnimation: logoEl ? getComputedStyle(logoEl).animationName : '',
        cardAnimation: cardEl ? getComputedStyle(cardEl).animationName : '',
      };
    });
    expect(initialAnimations.logoAnimation).not.toBe('none');
    expect(initialAnimations.logoAnimation).not.toBe('');
    expect(initialAnimations.cardAnimation).not.toBe('none');
    expect(initialAnimations.cardAnimation).not.toBe('');

    await page.emulateMedia({ reducedMotion: 'reduce' });
    const reducedAnimations = await page.evaluate(() => {
      const logoEl = document.querySelector('.login-shell [data-testid="ghostlink-logo"]');
      const cardEl = document.querySelector('.login-shell .login-card');
      return {
        logoAnimation: logoEl ? getComputedStyle(logoEl).animationName : '',
        cardAnimation: cardEl ? getComputedStyle(cardEl).animationName : '',
      };
    });
    expect(reducedAnimations.logoAnimation).toBe('none');
    expect(reducedAnimations.cardAnimation).toBe('none');

    expect(consoleErrors).toEqual([]);
    expect(pageErrors).toEqual([]);
  });

  test('authenticated Stage 2 workspace preserves rgb(14, 16, 21) shell background, GhostLink sidebar branding, and reduced-motion support', async ({
    page,
  }) => {
    const { consoleErrors, pageErrors } = attachErrorCollectors(page);
    await installApiMocks(page, 'authenticated');

    await page.addInitScript(() => {
      window.sessionStorage.setItem('sdlc_web_session_jwt', 'mock-ghostlink-jwt');
    });

    await page.goto(baseUrl, { waitUntil: 'networkidle' });

    const shell = page.getByTestId('s2-workspace-shell');
    await expect(shell).toBeVisible();

    const sidebarLogo = shell.locator('.s2-sidebar [data-testid="ghostlink-logo"]');
    await expect(sidebarLogo).toBeVisible();
    await expect(shell.locator('.s2-brand-name')).toHaveText('GhostLink');
    await expect(shell.locator('.s2-brand-sub')).toHaveText('神經網路協作節點');

    const primaryNav = shell.locator('nav[aria-label="GhostLink primary navigation"]');
    await expect(primaryNav).toBeVisible();

    const newPlanCta = page.getByTestId('s2-nav-new-plan');
    await expect(newPlanCta).toBeVisible();

    const shellStyles = await page.evaluate(() => {
      const s2Shell = document.querySelector('[data-testid="s2-workspace-shell"]');
      const cta = document.querySelector('[data-testid="s2-nav-new-plan"]');
      if (!s2Shell || !cta) return null;
      return {
        bgColor: getComputedStyle(s2Shell).backgroundColor,
        bgImage: getComputedStyle(s2Shell).backgroundImage,
        ctaBg: getComputedStyle(cta).backgroundColor,
        ctaColor: getComputedStyle(cta).color,
      };
    });
    expect(shellStyles).not.toBeNull();
    expect(shellStyles!.bgColor).toBe('rgb(14, 16, 21)');
    expect(shellStyles!.bgImage).not.toBe('none');
    expect(shellStyles!.ctaBg).toBe('rgb(6, 182, 212)');
    expect(shellStyles!.ctaColor).toBe('rgb(4, 17, 24)');

    const bodyText = await page.evaluate(() => document.body.innerText);
    expect(bodyText).not.toMatch(LEGACY_BRAND_REGEX);

    const wsSvg = shell.getByTestId('s2-workspace-map-svg');
    await expect(wsSvg).toBeVisible();

    const wsNodes = wsSvg.locator('g[data-testid^="s2-map-node-"]');
    const wsEdges = wsSvg.locator('path[data-testid^="workspace-map-edge-"]');
    expect(await wsNodes.count()).toBeGreaterThanOrEqual(2);
    expect(await wsEdges.count()).toBeGreaterThanOrEqual(1);

    const wsClipRect = wsSvg.locator('defs clipPath#s2-ws-card-clip rect');
    await expect(wsClipRect).toHaveCount(1);
    expect(await wsClipRect.getAttribute('width')).toBe('238');

    const wsInspection = await wsSvg.evaluate((svg) => {
      const attrValues: string[] = [];
      const collectAttrs = (el: Element) => {
        for (const attr of Array.from(el.attributes)) {
          attrValues.push(attr.value);
        }
      };
      collectAttrs(svg);
      for (const el of Array.from(svg.querySelectorAll('*'))) {
        collectAttrs(el);
      }

      const nodes = Array.from(svg.querySelectorAll<SVGGElement>('g[data-testid^="s2-map-node-"]'));
      const cards = nodes.map((g) => {
        const rect = g.querySelector<SVGRectElement>('rect.s2-map-node-rect');
        if (!rect) {
          throw new Error(`Missing card rect in ${g.getAttribute('data-testid')}`);
        }
        const cardRect = rect.getBoundingClientRect();
        const cardWidthAttr = rect.width.baseVal.value;
        const texts = Array.from(g.querySelectorAll<SVGTextElement>('text')).map((t) => {
          const tRect = t.getBoundingClientRect();
          const xVal = t.x.baseVal.numberOfItems > 0 ? t.x.baseVal.getItem(0).value : 0;
          return {
            clipPath: t.getAttribute('clip-path'),
            textAnchor: t.getAttribute('text-anchor'),
            x: xVal,
            computedLength: t.getComputedTextLength(),
            rectLeft: tRect.left,
            rectRight: tRect.right,
          };
        });
        return {
          cardWidthAttr,
          cardRectLeft: cardRect.left,
          cardRectRight: cardRect.right,
          texts,
        };
      });

      return { attrValues, cards };
    });

    const joinedAttrs = wsInspection.attrValues.join(' ');
    expect(joinedAttrs).not.toMatch(/#(?:6366f1|818cf8|c7d2fe)/i);
    expect(joinedAttrs).toMatch(/#06B6D4/i);
    expect(joinedAttrs).toMatch(/#22D3EE/i);
    expect(joinedAttrs).toMatch(/#A5F3FC/i);

    for (const card of wsInspection.cards) {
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

    const initialSidebarAnim = await sidebarLogo.evaluate(
      (el) => getComputedStyle(el).animationName,
    );
    expect(initialSidebarAnim).not.toBe('none');
    expect(initialSidebarAnim).not.toBe('');

    await page.emulateMedia({ reducedMotion: 'reduce' });
    const reducedSidebarAnim = await sidebarLogo.evaluate(
      (el) => getComputedStyle(el).animationName,
    );
    expect(reducedSidebarAnim).toBe('none');

    expect(consoleErrors).toEqual([]);
    expect(pageErrors).toEqual([]);
  });
});
