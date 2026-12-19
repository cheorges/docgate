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
https://docs.example.org/<branch>/private/   the GitHub accounts you allow
```

It is a single Go program in a distroless image of about 20 MB, running as a non-root user. Your
repository builds the docs, docgate stores and serves them, and a reverse proxy in front adds HTTPS.

## Docs for AI tools (MCP)

docgate serves the docs to AI tools over the [Model Context Protocol](https://modelcontextprotocol.io) at `/_mcp`:
Claude Code and other MCP clients list, read and search the pages of any branch, the private part after a GitHub
sign-in. This repository is also a Claude Code plugin marketplace; the `docgate` plugin connects Claude Code to an
instance:

```bash
claude plugin marketplace add cheorges/docgate
claude plugin install docgate@docgate
```

## Documentation

**[cheorges.github.io/docgate](https://cheorges.github.io/docgate/)**: getting started, configuration,
deploying with GitHub Actions, docs for AI tools (MCP) and Markdown best practices.

## License

MIT, see [LICENSE](LICENSE).
