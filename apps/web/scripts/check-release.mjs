import { readdir, readFile } from 'node:fs/promises';
import { join, extname } from 'node:path';
import { fileURLToPath } from 'node:url';

const root = new URL('../dist/', import.meta.url);
const forbidden = new Set(['.map', '.ts', '.tsx', '.jsx', '.vue', '.go', '.pem', '.key']);
let count = 0;
async function inspect(dir) {
  for (const e of await readdir(dir, { withFileTypes: true })) {
    if (e.name.startsWith('.') || forbidden.has(extname(e.name).toLowerCase())) {
      throw new Error('Unexpected source, debug or secret artifact: ' + e.name);
    }
    const path = join(dir, e.name);
    if (e.isDirectory()) { await inspect(path); continue; }
    if (!e.isFile()) throw new Error('Non-regular release artifact: ' + e.name);
    if (/\.(js|mjs|css)$/i.test(e.name)) {
      const content = await readFile(path, 'utf8');
      if (/sourceMappingURL\s*=/.test(content)) throw new Error('Debug mapping reference in ' + e.name);
      count++;
    }
  }
}
await inspect(fileURLToPath(root));
if (count === 0) throw new Error('No production assets found');
console.log('Verified production release assets: ' + count);
