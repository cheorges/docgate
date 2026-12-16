<script setup lang="ts">
// Renders site/public/openapi.json at build time: an overview table, then one compact block
// per operation. The Go tests keep the file in step with the routes docgate registers.
import spec from '../../public/openapi.json';

type Any = Record<string, any>;

const methods = ['get', 'put', 'post', 'delete', 'patch'];

// resolve follows a local $ref such as "#/components/responses/NotFound".
function resolve(obj: Any): Any {
  if (!obj || typeof obj.$ref !== 'string') return obj;
  return obj.$ref
    .replace(/^#\//, '')
    .split('/')
    .reduce((node: Any, key: string) => node?.[key], spec as Any);
}

function escape(s: string): string {
  return s.replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;').replace(/"/g, '&quot;');
}

// inline renders the only markdown the descriptions use: `code`.
function inline(s = ''): string {
  return escape(s).replace(/`([^`]+)`/g, '<code>$1</code>');
}

function access(security?: Any[]): { label: string; kind: string } {
  const schemes = (security ?? []).flatMap((s) => Object.keys(s));
  if (schemes.includes('deployToken')) return { label: 'deploy token', kind: 'token' };
  if (schemes.includes('session')) return { label: 'GitHub login', kind: 'login' };
  return { label: 'open', kind: 'open' };
}

function anchor(method: string, path: string): string {
  return (method + path).toLowerCase().replace(/[^a-z0-9]+/g, '-').replace(/-+$/, '');
}

function curl(method: string, path: string, kind: string): string {
  const parts = ['curl'];
  if (method !== 'get') parts.push(`-X ${method.toUpperCase()}`);
  if (kind === 'token') parts.push('-H "Authorization: Bearer $DEPLOY_TOKEN"');
  if (method === 'put') parts.push('--data-binary @site.tar.gz');
  parts.push(`https://docs.example.org${path.replace('{slug}', 'main')}`);
  return parts.join(' \\\n  ');
}

const tags: Any[] = (spec as Any).tags ?? [];

const groups = tags.map((tag) => {
  const operations: Any[] = [];
  for (const [path, item] of Object.entries((spec as Any).paths as Any)) {
    const shared: Any[] = (item.parameters ?? []).map(resolve);
    for (const method of methods) {
      const op = item[method];
      if (!op || !(op.tags ?? []).includes(tag.name)) continue;
      const auth = access(op.security);
      const params = [...shared, ...(op.parameters ?? []).map(resolve)];
      const body = op.requestBody
        ? Object.entries(op.requestBody.content ?? {}).map(([type, media]: [string, Any]) => ({
            type,
            description: media.schema?.description ?? op.requestBody.description ?? '',
          }))[0]
        : null;
      const responses = Object.entries(op.responses ?? {})
        .map(([code, r]) => ({ code, ...resolve(r as Any) }))
        .sort((a, b) => a.code.localeCompare(b.code));
      const example = Object.values(op.responses ?? {})
        .map((r: Any) => resolve(r)?.content?.['application/json']?.example)
        .find((e) => e !== undefined);
      operations.push({
        id: anchor(method, path),
        method: method.toUpperCase(),
        path,
        summary: op.summary,
        description: op.description,
        auth,
        params,
        body,
        responses,
        example: example === undefined ? null : JSON.stringify(example, null, 2),
        curl: path.startsWith('/_api/') ? curl(method, path, auth.kind) : null,
      });
    }
  }
  return { ...tag, operations };
});
</script>

<template>
  <div class="api">
    <table class="api-overview">
      <thead>
        <tr><th>Method</th><th>Path</th><th>Access</th><th>What</th></tr>
      </thead>
      <tbody>
        <template v-for="group in groups" :key="group.name">
          <tr v-for="op in group.operations" :key="op.id">
            <td><span class="api-method" :class="op.method.toLowerCase()">{{ op.method }}</span></td>
            <td><a :href="`#${op.id}`"><code>{{ op.path }}</code></a></td>
            <td><span class="api-access" :class="op.auth.kind">{{ op.auth.label }}</span></td>
            <td>{{ op.summary }}</td>
          </tr>
        </template>
      </tbody>
    </table>

    <section v-for="group in groups" :key="group.name">
      <h2 :id="group.name.toLowerCase().replace(/\s+/g, '-')">{{ group.name }}</h2>

      <div v-for="op in group.operations" :id="op.id" :key="op.id" class="api-op">
        <div class="api-op-head">
          <span class="api-method" :class="op.method.toLowerCase()">{{ op.method }}</span>
          <code class="api-path">{{ op.path }}</code>
          <span class="api-access" :class="op.auth.kind">{{ op.auth.label }}</span>
        </div>
        <p class="api-summary">{{ op.summary }}</p>
        <p v-if="op.description" v-html="inline(op.description)" />

        <dl class="api-details">
          <template v-if="op.params.length">
            <dt>Parameters</dt>
            <dd>
              <div v-for="p in op.params" :key="p.name + p.in">
                <code>{{ p.name }}</code> <span class="api-muted">({{ p.in }})</span>
                <span v-if="p.description" v-html="' ' + inline(p.description)" />
              </div>
            </dd>
          </template>
          <template v-if="op.body">
            <dt>Body</dt>
            <dd><code>{{ op.body.type }}</code> <span v-html="inline(op.body.description)" /></dd>
          </template>
          <dt>Responses</dt>
          <dd>
            <div v-for="r in op.responses" :key="r.code" class="api-response">
              <span class="api-code" :class="`c${r.code[0]}`">{{ r.code }}</span>
              <span v-html="inline(r.description)" />
            </div>
          </dd>
        </dl>

        <div v-if="op.example" class="language-json"><pre><code>{{ op.example }}</code></pre></div>
        <div v-if="op.curl" class="language-bash"><pre><code>{{ op.curl }}</code></pre></div>
      </div>
    </section>
  </div>
</template>

<style scoped>
.api-overview { display: table; width: 100%; font-size: 14px; }
.api-overview td { padding: 6px 12px; vertical-align: middle; }
.api-overview a { text-decoration: none; }

.api-method {
  display: inline-block; min-width: 4.2em; padding: 0 6px; border-radius: 4px; text-align: center;
  font: 600 12px/20px var(--vp-font-family-mono); color: #fff;
}
.api-method.get { background: #2563eb; }
.api-method.put { background: #b45309; }
.api-method.post { background: #15803d; }
.api-method.delete { background: #b91c1c; }

.api-access {
  display: inline-block; padding: 0 8px; border-radius: 999px; font-size: 12px; line-height: 20px;
  white-space: nowrap; border: 1px solid var(--vp-c-divider); color: var(--vp-c-text-2);
}
.api-access.token { border-color: transparent; background: var(--vp-c-brand-soft); color: var(--vp-c-brand-1); }
.api-access.login { border-color: transparent; background: var(--vp-c-default-soft); color: var(--vp-c-text-1); }

.api-op { margin: 28px 0; padding: 16px 20px; border: 1px solid var(--vp-c-divider); border-radius: 8px; }
.api-op-head { display: flex; align-items: center; gap: 10px; flex-wrap: wrap; }
.api-path { font-size: 15px; font-weight: 600; background: none; padding: 0; }
.api-op-head .api-access { margin-left: auto; }
.api-summary { margin: 10px 0 4px; font-weight: 600; }
.api-op p { margin: 6px 0; }
.api-muted { color: var(--vp-c-text-2); }

.api-details { display: grid; grid-template-columns: max-content 1fr; gap: 6px 18px; margin: 14px 0 0; font-size: 14px; }
.api-details dt { color: var(--vp-c-text-2); }
.api-details dd { margin: 0; }
.api-response { display: flex; gap: 10px; align-items: baseline; }
.api-code { font: 600 13px var(--vp-font-family-mono); min-width: 2.2em; }
.api-code.c2 { color: #15803d; } .api-code.c3 { color: var(--vp-c-text-2); }
.api-code.c4 { color: #b45309; } .api-code.c5 { color: #b91c1c; }
.dark .api-code.c2 { color: #4ade80; } .dark .api-code.c4 { color: #fbbf24; } .dark .api-code.c5 { color: #f87171; }

.api-op div[class^='language-'] { margin: 14px 0 0; }
</style>
