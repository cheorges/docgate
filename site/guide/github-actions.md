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

Do not set `base`; the workflow sets it. Use `withBase()` for paths you write by hand, e.g. a favicon in `head`.

### Markdown for AI tools

docgate's [MCP server](./mcp) reads Markdown, not HTML. Add `vitepress-plugin-llms` to both configurations, so every
build writes `llms.txt` and a `.md` copy of each page next to the HTML:

```bash
npm install --save-dev --save-exact vitepress-plugin-llms@1.15.0
```

```ts
// public/.vitepress/config.mts and private/.vitepress/config.mts
import { defineConfig } from 'vitepress';
import llmstxt from 'vitepress-plugin-llms';

export default defineConfig({
  vite: { plugins: [llmstxt()] },
  // ...
});
```

Without the plugin the docs still work in the browser; the MCP tools then answer that the branch has no Markdown.
Content that a Vue component renders at build time is missing from the Markdown; wrap a plain-text version in
`<llm-only>` if AI tools need it.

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
| `PUBLIC_SRC` | `public` | folder of the public part inside `DOCS_DIR`; empty if there is none |
| `PRIVATE_SRC` | `private` | folder of the private part inside `DOCS_DIR`; empty if there is none |

Commit it on the default branch; GitHub runs it from there when a branch is deleted. The next push publishes.

## What the workflow does

On every push:

1. makes the slug from the branch name
2. runs `npm ci` and builds both parts with the `base` `/<slug>/public/` and `/<slug>/private/`
3. uploads both parts to docgate, in a separate job
4. writes the address of the docs into the run summary

When a branch is deleted, it removes the branch's docs; a branch that was never published is skipped.

Only the upload and delete jobs get the deploy token, and they run no code from your repository or its
dependencies. Runs for the same branch never overlap.

## Branches and slugs

The slug is the branch name in lower case, every character other than `a-z` and `0-9` turned into `-`, no `-`
twice in a row or at either end, at most 63 characters.

| Branch | Address |
|---|---|
| `main` | `/main/public/`, `/main/private/` |
| `feature/New_Alarm` | `/feature-new-alarm/public/` |
| `release/2.0` | `/release-2-0/public/` |

::: warning Same slug, same docs
Branches that give the same slug, e.g. `feature/a_b` and `feature/a-b`, overwrite each other's docs.
:::

The start page `/` leads to the branch in `DEFAULT_BRANCH`, normally `main`.
