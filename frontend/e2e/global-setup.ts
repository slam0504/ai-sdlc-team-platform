import { execSync } from 'node:child_process';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

const __filename = fileURLToPath(import.meta.url);
const __dirname = path.dirname(__filename);
const frontendDir = path.resolve(__dirname, '..');

export default async function globalSetup(): Promise<void> {
  if (process.env.SKIP_FRONTEND_BUILD === '1') {
    return;
  }
  execSync('npm run build', {
    cwd: frontendDir,
    stdio: 'inherit',
  });
}
