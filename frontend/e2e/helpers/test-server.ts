import { execFileSync, spawn, type ChildProcess } from 'node:child_process';
import crypto from 'node:crypto';
import fs from 'node:fs';
import http from 'node:http';
import net from 'node:net';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import { Client } from 'pg';

const __filename = fileURLToPath(import.meta.url);
const __dirname = path.dirname(__filename);
const frontendDir = path.resolve(__dirname, '..', '..');
const repoRoot = path.resolve(frontendDir, '..');
const distDir = path.join(frontendDir, 'dist');

const DEFAULT_TEST_DB_URL = 'postgres://sdlc:sdlc@127.0.0.1:54329/sdlc_test?sslmode=disable';

export interface SeedNodeSpec {
  buId: string;
  title: string;
  summary: string;
  visibilityGroup: string;
  rules?: string[];
  cornerCases?: string[];
}

export interface TestEnvironment {
  baseUrl: string;
  apiBaseUrl: string;
  stop: () => Promise<void>;
}

async function getFreePort(): Promise<number> {
  return new Promise((resolve, reject) => {
    const srv = net.createServer();
    srv.unref();
    srv.on('error', reject);
    srv.listen(0, '127.0.0.1', () => {
      const addr = srv.address();
      if (!addr || typeof addr === 'string') {
        srv.close(() => reject(new Error('failed to allocate free port')));
        return;
      }
      const { port } = addr;
      srv.close((err) => {
        if (err) reject(err);
        else resolve(port);
      });
    });
  });
}

function withSearchPath(rawUrl: string, schema: string): string {
  const u = new URL(rawUrl);
  u.searchParams.set('search_path', schema);
  return u.toString();
}

async function waitForHealth(url: string, timeoutMs: number, getLogs: () => string): Promise<void> {
  const deadline = Date.now() + timeoutMs;
  let lastErr = '';
  while (Date.now() < deadline) {
    try {
      const res = await fetch(url);
      if (res.status === 200) {
        return;
      }
      lastErr = `HTTP ${res.status}`;
    } catch (err) {
      lastErr = err instanceof Error ? err.message : String(err);
    }
    await new Promise((r) => setTimeout(r, 250));
  }
  throw new Error(`API server did not become healthy at ${url}: ${lastErr}\nLogs:\n${getLogs()}`);
}

function contentTypeFor(filePath: string): string {
  const ext = path.extname(filePath).toLowerCase();
  switch (ext) {
    case '.html':
      return 'text/html; charset=utf-8';
    case '.js':
    case '.mjs':
      return 'application/javascript; charset=utf-8';
    case '.css':
      return 'text/css; charset=utf-8';
    case '.json':
      return 'application/json; charset=utf-8';
    case '.svg':
      return 'image/svg+xml';
    case '.png':
      return 'image/png';
    default:
      return 'application/octet-stream';
  }
}

function proxyRequest(
  req: http.IncomingMessage,
  res: http.ServerResponse,
  targetHost: string,
  targetPort: number,
): void {
  const headers: http.OutgoingHttpHeaders = { ...req.headers };
  headers.host = `${targetHost}:${targetPort}`;
  const proxyReq = http.request(
    {
      hostname: targetHost,
      port: targetPort,
      path: req.url,
      method: req.method,
      headers,
    },
    (proxyRes) => {
      res.writeHead(proxyRes.statusCode || 502, proxyRes.headers);
      proxyRes.pipe(res, { end: true });
    },
  );
  proxyReq.on('error', (err) => {
    if (!res.headersSent) {
      res.writeHead(502, { 'Content-Type': 'application/json; charset=utf-8' });
    }
    res.end(JSON.stringify({ error: `proxy error: ${err.message}` }));
  });
  req.pipe(proxyReq, { end: true });
}

function startStaticAndProxyServer(apiPort: number, webPort: number): Promise<http.Server> {
  return new Promise((resolve, reject) => {
    const srv = http.createServer((req, res) => {
      const reqUrl = req.url || '/';
      const pathname = reqUrl.split('?')[0] || '/';

      if (
        pathname === '/healthz' ||
        pathname === '/readyz' ||
        pathname === '/mcp' ||
        pathname.startsWith('/api/')
      ) {
        proxyRequest(req, res, '127.0.0.1', apiPort);
        return;
      }

      const relPath = pathname === '/' ? 'index.html' : pathname.replace(/^\/+/, '');
      const candidate = path.resolve(distDir, relPath);
      const safeInsideDist = candidate === distDir || candidate.startsWith(distDir + path.sep);

      let fileToServe = path.join(distDir, 'index.html');
      if (safeInsideDist && fs.existsSync(candidate) && fs.statSync(candidate).isFile()) {
        fileToServe = candidate;
      }

      if (!fs.existsSync(fileToServe)) {
        res.writeHead(500, { 'Content-Type': 'text/plain; charset=utf-8' });
        res.end('frontend/dist not built');
        return;
      }

      res.setHeader('Content-Type', contentTypeFor(fileToServe));
      res.setHeader('X-Content-Type-Options', 'nosniff');
      res.setHeader('X-Frame-Options', 'DENY');
      res.setHeader('Referrer-Policy', 'no-referrer');
      res.writeHead(200);
      fs.createReadStream(fileToServe).pipe(res);
    });

    srv.on('error', reject);
    srv.listen(webPort, '127.0.0.1', () => resolve(srv));
  });
}

export async function seedNodeViaAPI(
  apiBaseUrl: string,
  token: string,
  seed: SeedNodeSpec,
): Promise<void> {
  const res = await fetch(`${apiBaseUrl}/api/v1/business-units/${seed.buId}/decision-nodes`, {
    method: 'POST',
    headers: {
      'Content-Type': 'application/json',
      Authorization: `Bearer ${token}`,
      'If-Match': '"0"',
      'Idempotency-Key': crypto.randomUUID(),
    },
    body: JSON.stringify({
      node_type: 'promise',
      title: seed.title,
      summary: seed.summary,
      visibility_group: seed.visibilityGroup,
      rules: seed.rules ?? [`${seed.buId} baseline rule`],
      corner_cases: seed.cornerCases ?? [`${seed.buId} corner case`],
    }),
  });
  if (res.status !== 201) {
    throw new Error(`seed node ${seed.title} in ${seed.buId} failed (${res.status}): ${await res.text()}`);
  }
}

export async function startTestEnvironment(options: {
  schemaPrefix: string;
  binaryPrefix: string;
  seeds: SeedNodeSpec[];
}): Promise<TestEnvironment> {
  const baseDbUrl = (process.env.TEST_DATABASE_URL || '').trim() || DEFAULT_TEST_DB_URL;
  const testSchema = `${options.schemaPrefix}_${crypto.randomBytes(6).toString('hex')}`;

  const pgClient = new Client({ connectionString: baseDbUrl });
  let apiProc: ChildProcess | null = null;
  let apiServerBinary = '';
  let webServer: http.Server | null = null;
  let apiLogs = '';

  const stop = async () => {
    if (webServer) {
      const srv = webServer;
      webServer = null;
      await new Promise<void>((resolve) => srv.close(() => resolve()));
    }
    if (apiProc && !apiProc.killed) {
      const proc = apiProc;
      apiProc = null;
      proc.kill('SIGTERM');
      await new Promise<void>((resolve) => {
        const timer = setTimeout(() => {
          if (!proc.killed) proc.kill('SIGKILL');
          resolve();
        }, 3000);
        proc.once('exit', () => {
          clearTimeout(timer);
          resolve();
        });
      });
    }
    if (apiServerBinary && fs.existsSync(apiServerBinary)) {
      fs.rmSync(apiServerBinary, { force: true });
      apiServerBinary = '';
    }
    if (testSchema) {
      await pgClient.query(`DROP SCHEMA IF EXISTS ${testSchema} CASCADE`).catch(() => {});
    }
    await pgClient.end().catch(() => {});
  };

  try {
    await pgClient.connect();
    await pgClient.query(`CREATE SCHEMA ${testSchema}`);

    const scratchDir = path.join(repoRoot, '.scratch');
    fs.mkdirSync(scratchDir, { recursive: true });
    apiServerBinary = path.join(
      scratchDir,
      `${options.binaryPrefix}-${crypto.randomBytes(4).toString('hex')}`,
    );

    execFileSync('go', ['build', '-o', apiServerBinary, './cmd/server'], {
      cwd: path.join(repoRoot, 'backend'),
      stdio: 'pipe',
    });

    const apiPort = await getFreePort();
    const webPort = await getFreePort();
    const schemaDbUrl = withSearchPath(baseDbUrl, testSchema);
    const baseUrl = `http://127.0.0.1:${webPort}`;
    const apiBaseUrl = `http://127.0.0.1:${apiPort}`;

    apiProc = spawn(apiServerBinary, [], {
      cwd: repoRoot,
      env: {
        ...process.env,
        APP_ENV: 'development',
        DEV_MOCK_LOGIN: 'true',
        LLM_PROVIDER: 'mock',
        HTTP_ADDR: `127.0.0.1:${apiPort}`,
        DATABASE_URL: schemaDbUrl,
        SEED_DIRECTORY_PATH: path.join(repoRoot, 'seed', 'mock_directory.yaml'),
        GATE_MATRIX_PATH: path.join(repoRoot, 'policy', 'gate-signoff-matrix.yaml'),
        MCP_ENDPOINT: `${baseUrl}/mcp`,
      },
      stdio: ['ignore', 'pipe', 'pipe'],
    });
    apiProc.stdout?.on('data', (chunk) => {
      apiLogs += chunk.toString();
    });
    apiProc.stderr?.on('data', (chunk) => {
      apiLogs += chunk.toString();
    });

    await waitForHealth(`${apiBaseUrl}/api/v1/health`, 30_000, () => apiLogs);

    const loginRes = await fetch(`${apiBaseUrl}/api/v1/auth/dev-login`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ email: 'uria.buowner@example.com' }),
    });
    if (loginRes.status !== 200) {
      throw new Error(`seed dev-login failed (${loginRes.status}): ${await loginRes.text()}`);
    }
    const loginJson = (await loginRes.json()) as { access_token: string };
    for (const seed of options.seeds) {
      await seedNodeViaAPI(apiBaseUrl, loginJson.access_token, seed);
    }

    webServer = await startStaticAndProxyServer(apiPort, webPort);
    return { baseUrl, apiBaseUrl, stop };
  } catch (err) {
    await stop();
    throw err;
  }
}
