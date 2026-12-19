# Docs for AI tools (MCP)

docgate serves the docs to AI tools such as Claude Code over the [Model Context Protocol](https://modelcontextprotocol.io)
(MCP), at `/_mcp`.

| Tool | What it does |
|---|---|
| `list_pages` | Lists the pages of a branch with path and title |
| `read_page` | Returns one page as Markdown |
| `search_docs` | Finds pages that contain words, best first, with a snippet |
| `list_branches` | Lists the branches with docs, after [sign-in](#sign-in-for-the-private-part) |

The tools take a `branch` and an `area` (`public`, `private` or `all`); the defaults are the default branch and the
public part. They read the Markdown copies of the pages, see [Markdown best practices](./markdown).

## Install the Claude Code plugin

```bash
claude plugin marketplace add cheorges/docgate
claude plugin install docgate@docgate
```

Claude Code asks for the MCP address, e.g. `https://docs.example.org/_mcp`. More instances:

```bash
claude mcp add --transport http docs-example https://docs.example.org/_mcp
```

The plugin also brings a skill for looking things up in the docs.

## Sign-in for the private part

When Claude asks for the private part, Claude Code shows the server as needing authentication:

1. Run `/mcp`, pick the docgate server and choose **Authenticate**.
2. Log in with GitHub in the browser.
3. Choose **Allow** on the docgate page.
4. Ask again. The tools now read both parts, and `list_branches` is added.

The accounts in `ALLOWED_USERS` may sign in, for `SESSION_TTL` from the login, like in the browser. `MCP_CLIENTS`
lists the programs that may sign in; the default is Claude Code.

## Sizes

- One search reads up to 2,000 pages and 20 MB.
- `read_page` returns up to 200 KB of a page.
