// Builds the demo docs in site/ like the deploy workflow does, and uploads them to docgate as
// the branch main. Runs in the publisher container of compose.yaml:
//   node /publish.mjs build    builds both parts into /work/site.tar.gz
//   node /publish.mjs upload   sends /work/site.tar.gz to docgate
//
// site/ holds two VitePress projects over the same pages: v1/ (VitePress 1) and v2/ (VitePress
// 2). VITEPRESS picks one, v1 by default.
import { execFileSync } from 'node:child_process';
import { cpSync, existsSync, readdirSync, readFileSync, rmSync } from 'node:fs';
import { join } from 'node:path';

const slug = 'main';
const work = '/work';
const archive = join(work, 'site.tar.gz');
const run = (cmd, args, cwd, env) =>
  execFileSync(cmd, args, { cwd, stdio: 'inherit', env: { ...process.env, ...env } });

function build() {
  const project = process.env.VITEPRESS || 'v1';
  if (!['v1', 'v2'].includes(project)) {
    console.error(`VITEPRESS is ${project}; use v1 or v2`);
    process.exit(2);
  }
  const src = join(work, 'src');
  const out = join(work, 'out');
  rmSync(out, { recursive: true, force: true });
  // The host's node_modules belong to another platform; build from a copy without them. The
  // copy's own node_modules (v1/node_modules, v2/node_modules) stay in /work between runs, so npm
  // ci runs once per project. Everything else is copied fresh.
  const clear = (dir, keep) => {
    if (!existsSync(dir)) return;
    for (const name of readdirSync(dir).filter((n) => !keep.includes(n))) {
      rmSync(join(dir, name), { recursive: true, force: true });
    }
  };
  clear(src, ['v1', 'v2']);
  clear(join(src, 'v1'), ['node_modules']);
  clear(join(src, 'v2'), ['node_modules']);
  cpSync('/site', src, {
    recursive: true,
    // Keeps the file dates: without git, they stand in for each page's last update.
    preserveTimestamps: true,
    filter: (path) => !path.includes('node_modules') && !path.includes('.vitepress/dist') && !path.includes('.vitepress/cache'),
  });
  const cwd = join(src, project);
  run('npm', ['ci', '--no-audit', '--no-fund', '--loglevel=error'], cwd);
  for (const part of ['public', 'private']) {
    run('npx', ['vitepress', 'build', part, '--base', `/${slug}/${part}/`, '--outDir', join(out, part)], cwd, {
      DOCS_SITE_URL: `http://localhost:8080/${slug}/${part}/`,
    });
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
