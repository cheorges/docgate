// Builds the demo docs in site/ like the deploy workflow does, and uploads them to docgate as
// the branch main. Runs in the publisher container of compose.yaml:
//   node /publish.mjs build    builds both parts into /work/site.tar.gz
//   node /publish.mjs upload   sends /work/site.tar.gz to docgate
import { execFileSync } from 'node:child_process';
import { cpSync, readFileSync, rmSync } from 'node:fs';
import { join } from 'node:path';

const slug = 'main';
const work = '/work';
const archive = join(work, 'site.tar.gz');
const run = (cmd, args, cwd) => execFileSync(cmd, args, { cwd, stdio: 'inherit' });

function build() {
  const src = join(work, 'src');
  const out = join(work, 'out');
  rmSync(out, { recursive: true, force: true });
  // The host's node_modules belong to another platform; build from a copy without them. The
  // copy's own node_modules stay in /work between runs, so npm ci runs once.
  cpSync('/site', src, {
    recursive: true,
    filter: (path) => !path.includes('node_modules') && !path.includes('.vitepress/dist') && !path.includes('.vitepress/cache'),
  });
  run('npm', ['ci', '--no-audit', '--no-fund', '--loglevel=error'], src);
  for (const part of ['public', 'private']) {
    run('npx', ['vitepress', 'build', part, '--base', `/${slug}/${part}/`, '--outDir', join(out, part)], src);
  }
  run('tar', ['-czf', archive, '-C', out, '.']);
}

async function upload() {
  const res = await fetch(`http://localhost:8080/_api/v1/sites/${slug}`, {
    method: 'PUT',
    headers: { Authorization: `Bearer ${process.env.DEPLOY_TOKEN}` },
    body: readFileSync(archive),
  });
  if (!res.ok) {
    console.error(`upload answered ${res.status}: ${await res.text()}`);
    process.exit(1);
  }
  console.log(`uploaded the demo docs as branch ${slug}`);
}

const step = process.argv[2];
if (step === 'build') build();
else if (step === 'upload') await upload();
else {
  console.error('usage: node publish.mjs build|upload');
  process.exit(2);
}
