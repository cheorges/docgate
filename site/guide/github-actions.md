# Deploying with GitHub Actions

A workflow in your repository publishes the docs of each branch to docgate and removes them when the branch is
deleted.

## What your docs need

Two VitePress folders, one for the public and one for the private part, each with its own configuration, next to
one `package.json`:

```
docs/
├── package.json             vitepress as a dependency
├── package-lock.json
├── public/
│   ├── .vitepress/config.mts
│   └── index.md
└── private/
    ├── .vitepress/config.mts
    └── index.md
```

The workflow sets `base` for each part. Use `withBase()` for paths you write by hand, e.g. a favicon in `head`.

### Docs in Markdown: best practices

Each part is its own VitePress build. These settings make both work well in the browser and for docgate's
[MCP server](./mcp), which reads a Markdown copy of every page.

**Markdown copies with `vitepress-plugin-llms`.** Add the plugin to both configurations; every build then writes
`llms.txt` and a `.md` copy of each page next to the HTML:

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

**Clean addresses.** With `cleanUrls: true` pages have addresses like `/main/public/guide/setup`; docgate serves
them as they are.

**One page, one topic, one heading.** Start each page with a single `# ` heading that names its topic. The heading
is the page title in `list_pages` and in search results, and search ranks words in headings higher. A
`description` in the front matter goes into `llms.txt`.

**Text for everyone, components for the browser.** Write content as Markdown text, so it appears in the browser and
in the Markdown copy. Content that a Vue component renders at build time reaches AI tools through a plain-text
version in `<llm-only>`; browser-only parts go into `<llm-exclude>`.

**Private pages in the private folder.** Each part carries its own pages, search index and assets, so whatever
lies in `private/` stays behind the GitHub login, in the browser and over MCP.

**Links between the parts.** In `nav` or a hero action, link to the other part with a path relative to the base and
`target: '_self'`, so the browser loads the other build:

```ts
nav: [{ text: 'Internal docs', link: '/../private/', target: '_self' }],
```

The path ends with `/`, and works for every branch and page depth. For logging out, put plain HTML into a page:
`<a href="/_auth/logout" target="_self">Log out</a>`.

**Paths you write by hand** use `withBase()`, e.g. a favicon in `head`.

## 1. Add the address and the token

In your repository:

```bash
gh variable set DOCS_HOST_URL --body "https://docs.example.org"
gh secret set DOCS_DEPLOY_TOKEN   # paste the DEPLOY_TOKEN of the installation
```

Set `DOCS_HOST_URL` as a variable: as a secret, GitHub shows it as `***` in the log.

## 2. Add the workflow

Fetch [`examples/deploy-docs.yml`](https://github.com/cheorges/docgate/blob/main/examples/deploy-docs.yml) into
your repository:

```bash
mkdir -p .github/workflows
curl -fsSL -o .github/workflows/docs.yml \
  https://raw.githubusercontent.com/cheorges/docgate/main/examples/deploy-docs.yml
```

Adjust the settings under `env` at its top:

| Setting | Default | Meaning |
|---|---|---|
| `DOCS_DIR` | `docs` | folder with `package.json` and `package-lock.json` |
| `PUBLIC_SRC` | `public` | folder of the public part inside `DOCS_DIR`; empty for docs with a private part alone |
| `PRIVATE_SRC` | `private` | folder of the private part inside `DOCS_DIR`; empty for docs with a public part alone |

Commit it on the default branch; GitHub runs it from there when a branch is deleted. The next push publishes.

## What the workflow does

On every push:

1. makes the slug from the branch name
2. runs `npm ci` and builds both parts with the `base` `/<slug>/public/` and `/<slug>/private/`
3. uploads both parts to docgate, in a separate job
4. writes the address of the docs into the run summary

When a branch is deleted, it removes the branch's docs.

The deploy token goes to the upload and delete jobs alone, which run docgate's own steps. Runs for the same branch
go one after the other.

## Branches and slugs

The slug is the branch name in lower case, with every run of characters other than `a-z` and `0-9` turned into a
single `-`, trimmed at both ends, at most 63 characters.

| Branch | Address |
|---|---|
| `main` | `/main/public/`, `/main/private/` |
| `feature/New_Alarm` | `/feature-new-alarm/public/` |
| `release/2.0` | `/release-2-0/public/` |

::: warning Same slug, same docs
Branches that give the same slug, e.g. `feature/a_b` and `feature/a-b`, overwrite each other's docs.
:::

The start page `/` leads to the branch in `DEFAULT_BRANCH`, normally `main`.
