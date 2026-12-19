# Docs for AI tools (MCP)

Every docgate instance also serves its docs to AI tools such as Claude Code, over the
[Model Context Protocol](https://modelcontextprotocol.io) (MCP). The address is the instance's address with `/_mcp`,
e.g. `https://docs.example.org/_mcp`; the [info page](./configuration#addresses) `/_info` shows it.

| Tool | What it does |
|---|---|
| `list_pages` | Lists the pages of a branch with path and title |
| `read_page` | Returns one page as Markdown |
| `search_docs` | Finds pages that contain words, best first, with a snippet |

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

## Limits

- One search reads at most 2,000 pages and 20 MB; a larger site gets results from the pages read so far, and the
  answer says so.
- `read_page` returns at most 200 KB of a page.
- Content that a Vue component renders at build time is missing from the Markdown.
