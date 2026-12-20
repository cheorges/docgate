# Markdown best practices

How to build VitePress docs for docgate, so they read well in the browser and through the [MCP server](./mcp).
`demo/site` in the repository follows these practices; the [local demo](https://github.com/cheorges/docgate#try-it-locally) serves it.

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

## Pages

- One topic per page, with one `# ` heading that names it. The heading is the page title in `list_pages` and in
  search results, and search ranks words in headings higher.
- A `description` in the front matter goes into `llms.txt`.
- Write content as Markdown text. For content a Vue component renders, add a plain-text version in `<llm-only>`;
  browser-only parts go into `<llm-exclude>`.
- Private pages go into the private folder. Each part has its own pages, search index and assets.

## Addresses and links

- `cleanUrls: true` gives addresses like `/main/public/guide/setup`.
- The workflow sets `base`. Use `withBase()` for paths you write by hand, e.g. a favicon in `head`.
- Link to the other part with a path relative to the base and `target: '_self'`:

  ```ts
  nav: [{ text: 'Internal docs', link: '/../private/', target: '_self' }],
  ```

- Log out with plain HTML in a page: `<a href="/_auth/logout" target="_self">Log out</a>`.

## User menu in the private part

[`/_auth/me`](./api#get-auth-me) tells a page who is logged in. This component puts the GitHub profile
picture at the right end of the navigation bar; a click opens a menu with picture, name and a link to log out. Put
both files into `private/.vitepress/theme/`. Without docgate behind the page, in `vitepress dev` or in the public
part, the menu stays hidden. The [local demo](https://github.com/cheorges/docgate#try-it-locally) shows it after the
login as demo-reader.

::: code-group

<<< @/../examples/user-menu/UserMenu.vue

<<< @/../examples/user-menu/index.ts

:::

The picture is the one GitHub reported at the login; sessions from before docgate kept it get GitHub's picture for
the account number. Either way it loads from GitHub's servers, so GitHub learns the reader's address whenever a page
with the menu loads.
