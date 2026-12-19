<p align="center">
  <img src="site/public/logo.svg" width="112" height="112" alt="">
</p>

<h1 align="center">docgate</h1>

<p align="center">Docs for every branch, open to all or only to your team.</p>

docgate serves the VitePress documentation of one GitHub repository, one copy per branch, each with a
public part and a private part behind a GitHub login. GitHub Actions builds the docs and uploads them;
a new version is live within seconds and switches over atomically.

![A new branch is pushed, the GitHub Actions workflow builds and uploads its docs, docgate lists the branch, and its address shows the docs](site/public/overview.gif)

```
https://docs.example.org/<branch>/public/    anyone
https://docs.example.org/<branch>/private/   only the GitHub accounts you allow
```

It is a single Go program in a distroless image of about 20 MB, running as a non-root user. It does
not build anything and does not speak TLS: put a reverse proxy with HTTPS in front of it.

## Docs for AI tools (MCP)

docgate also serves the docs to AI tools over the [Model Context Protocol](https://modelcontextprotocol.io), at
`https://docs.example.org/_mcp`. Claude Code and other MCP clients can list, read and search the pages of any
branch: the public part without sign-in, the private part after the same GitHub login as in the browser.

This repository is also a Claude Code plugin marketplace. The `docgate` plugin connects Claude Code to a docgate
instance and brings a skill that has Claude look things up in your docs before it guesses:

```bash
claude plugin marketplace add cheorges/docgate
claude plugin install docgate@docgate
```

Claude Code then asks for the instance's MCP address, shown on its `/_info` page. More instances:
`claude mcp add --transport http <name> https://<instance>/_mcp`.

## Documentation

**[cheorges.github.io/docgate](https://cheorges.github.io/docgate/)**: getting started, configuration and
deploying with GitHub Actions, and docs for AI tools (MCP).

## License

MIT, see [LICENSE](LICENSE).
