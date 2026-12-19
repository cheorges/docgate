# Docs for AI tools (MCP)

Every docgate instance also serves its docs to AI tools such as Claude Code, over the
[Model Context Protocol](https://modelcontextprotocol.io) (MCP). The address is the instance's address with `/_mcp`,
e.g. `https://docs.example.org/_mcp`; the [info page](./configuration#addresses) `/_info` shows it.

| Tool | What it does |
|---|---|
| `list_pages` | Lists the pages of a branch with path and title |
| `read_page` | Returns one page as Markdown |
| `search_docs` | Finds pages that contain words, best first, with a snippet |
| `list_branches` | Lists the branches with docs; only after [sign-in](#sign-in-for-the-private-part) |

Every tool reads the default branch unless it is given another one (`branch`, as it appears in the docs address),
and the public part unless it asks for another (`area`).

The tools read Markdown, not HTML: the docs must be built with `vitepress-plugin-llms`, see
[Markdown for AI tools](./github-actions#markdown-for-ai-tools).

## Install the Claude Code plugin

```bash
claude plugin marketplace add cheorges/docgate
claude plugin install docgate@docgate
```

Claude Code asks for the MCP address of one docgate instance; change it later in `/plugin`. Each further instance
is one more MCP server:

```bash
claude mcp add --transport http docs-example https://docs.example.org/_mcp
```

The plugin also brings a skill that tells Claude to look things up in the docs before it assumes how a project
works, and to name the page it answers from.

## Sign-in for the private part

Without sign-in the tools read the public part. When Claude asks for the private part (`area: "private"`), docgate
answers that a sign-in is needed, and Claude Code shows the server as needing authentication:

1. Run `/mcp`, pick the docgate server and choose **Authenticate**.
2. The browser opens docgate. If you are not logged in yet, log in with GitHub, as for the private docs in the
   browser.
3. docgate asks whether Claude Code may read the documentation. Choose **Allow**; the browser returns to Claude Code.
4. Ask again. With the sign-in the tools read both parts, and a fourth tool, `list_branches`, lists the branches.

The same accounts as in the browser may sign in: those in `ALLOWED_USERS`. A sign-in lasts as long as a browser login
(`SESSION_TTL`) and is not extended by use; Claude Code renews its one-hour access in the background. An account
removed from `ALLOWED_USERS` loses access when docgate restarts with the new setting. Changing `SESSION_SECRET` ends
every sign-in, in the browser and in AI tools.

docgate lets only known programs sign in: `MCP_CLIENTS` lists them by the address of their client description and is
set to Claude Code by default. docgate gives its own tokens to the program; the GitHub login never leaves docgate.

## Limits

- One search reads at most 2,000 pages and 20 MB; a larger site gets results from the pages read so far, and the
  answer says so.
- `read_page` returns at most 200 KB of a page.
- Content that a Vue component renders at build time is missing from the Markdown.
