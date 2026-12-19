---
description: Content for the browser and content for AI tools.
---

# For AI tools

`vitepress-plugin-llms` writes a Markdown copy of every page, which docgate's MCP tools read. Two tags shape it:

<llm-only>

This paragraph is in the Markdown copy only. AI tools read it; the browser shows nothing. Use it for a plain-text
version of content that a Vue component renders.

</llm-only>

<llm-exclude>

This paragraph is in the browser only and left out of the Markdown copy, e.g. for navigation hints that make no sense
to an AI tool.

</llm-exclude>
