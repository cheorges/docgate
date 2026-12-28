# Project setup

How to set up the VitePress projects of a docs repository for docgate, once. Both parts, `public/` and
`private/`, are projects of their own and need the same settings. The
[local demo](https://github.com/cheorges/docgate#try-it-locally) uses them.

## Markdown copies

Add `vitepress-plugin-llms` to the configuration of both parts. Every build then writes `llms.txt` and a `.md` copy
of each page next to the HTML, which the MCP tools read.

```bash
npm install --save-dev --save-exact vitepress-plugin-llms@1.15.0
```

```ts
// public/.vitepress/config.mts and private/.vitepress/config.mts
import { defineConfig } from 'vitepress';
import llmstxt from 'vitepress-plugin-llms';

export default defineConfig({
  cleanUrls: true,
  vite: { plugins: [llmstxt()] },
  // ...
});
```

## Addresses

- `cleanUrls: true` gives addresses like `/main/public/guide/setup`.
- The workflow sets `base`. Use `withBase()` for paths you write by hand, e.g. a favicon in `head`.
