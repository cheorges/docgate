# Try it locally

The demo runs docgate on your computer with template docs and a GitHub mock for the login. It needs Docker.

```bash
git clone https://github.com/cheorges/docgate && cd docgate
demo/run-demo.sh
```

The script builds docgate and the mock, builds the docs in `demo/site` and uploads them as the branch `main`:

| Address | What |
|---|---|
| `http://localhost:8080/` | the public part |
| `http://localhost:8080/main/private/` | the private part, after the login |

At login, docgate sends you to the GitHub mock on `localhost:8081`. It offers two accounts: **demo-reader** reads the private part, **demo-visitor** gets docgate's page
with its account number.

## VitePress 1 or 2

`demo/site` builds the same pages with VitePress 1 (`v1/`, the default) or VitePress 2 (`v2/`):

```bash
demo/run-demo.sh start v2
```

`demo/run-demo.sh start v1` switches back. The docs are in English and German, with a light and a dark theme. The
start page repeats docgate's own, the other pages hold placeholder text; the private part has its own colours. **Log in** in the nav opens the private part, **Log out** leaves it.

## With Claude Code

```bash
claude mcp add --transport http docgate-demo http://localhost:8080/_mcp
```

For the private part, run `/mcp`, pick `docgate-demo`, choose **Authenticate**, sign in as demo-reader and allow
access. More: [Docs for AI tools (MCP)](./mcp).

## Your own docs

In `demo/site`, the pages sit in `content/`, the settings in `shared/config.ts`; `v1/` and `v2/` only name the
VitePress version. For the docs of your project, a single VitePress folder is enough: one `.vitepress/config.mts`
with what you need from `shared/config.ts`, and the pages next to it, following the
[Markdown best practices](./markdown). After a change, `demo/run-demo.sh` uploads the new version.

## Stop

```bash
demo/run-demo.sh stop
```

This removes the containers, the uploaded docs and the demo's secrets.
