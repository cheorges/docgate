---
description: Reading these docs from Claude Code over MCP.
---

# Ask Claude

docgate serves these pages to Claude Code over MCP at `http://localhost:8080/_mcp`:

```bash
claude mcp add --transport http docgate-demo http://localhost:8080/_mcp
```

Then ask Claude, for example: "What does the release checklist of the demo docs say?" The checklist is in the private
part, so Claude Code asks you to sign in: run `/mcp`, pick `docgate-demo`, choose **Authenticate** and sign in as
demo-reader.
