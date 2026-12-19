---
name: docgate-docs
description: Use the docgate MCP tools (list_pages, read_page, search_docs) to answer questions about a project whose docs a docgate instance serves, before assuming how the project works. Use when the user asks how something in the project works, how to set it up or run it, what a process or rule says, or names a page of the docs.
---

# Answering from docgate docs

Each docgate MCP server (`docgate` from this plugin, or more added with `claude mcp add`) serves the docs of one
project. Its instructions name the project; pick the server whose docs fit the question.

1. Search first: `search_docs` with a few distinctive words. Read the best hits with `read_page`; a snippet alone is
   not enough to answer.
2. Answer from what the pages say and name the page path you used, e.g. `public/guide/setup`.
3. Branches: the tools read the default branch. If the user works on a feature branch, pass `branch` with the branch
   name as it appears in the docs address (`feature/login` becomes `feature-login`).
4. Private docs: `area: "private"` or `"all"` reads the part behind the GitHub login. If the server answers that
   sign-in is required, tell the user to run `/mcp`, pick the docgate server and choose "Authenticate". After the
   sign-in, repeat the call.
5. If a tool says the branch has no Markdown, the docs build lacks `vitepress-plugin-llms`; say so instead of guessing.
