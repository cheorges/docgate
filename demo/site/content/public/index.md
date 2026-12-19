---
layout: home
title: docgate

hero:
  name: docgate
  text: Docs for every branch, open to all or only to your team
  tagline: Push a branch and its docs are online seconds later. One part is open to anyone, the other only to people you choose.
  image:
    src: /logo.svg
    alt: The docgate mark, a torii gate
  actions:
    - theme: brand
      text: Get started
      link: https://cheorges.github.io/docgate/guide/getting-started
    - theme: alt
      text: Deploy with GitHub Actions
      link: https://cheorges.github.io/docgate/guide/github-actions
    - theme: alt
      text: Docs for AI tools
      link: https://cheorges.github.io/docgate/guide/mcp

features:
  - title: Review docs before you merge
    details: Every branch gets its own address, so reviewers read the docs of an open pull request. Deleting the branch removes them.
  - title: Open to all, or only to your team
    details: Each branch has a public and a private part. The private part needs a GitHub login, and you decide who gets in.
  - title: Online seconds after a push
    details: Your repository builds the docs and sends them to docgate, one Docker container on your own server. Readers switch to the complete new version at once.
  - title: Ask your docs from Claude
    details: A built-in MCP server lets Claude Code and other AI tools list, read and search the docs of any branch. The private part opens after the same GitHub login as in the browser.
---

## How it works

docgate serves the [VitePress](https://vitepress.dev) docs of one GitHub repository.

![A new branch is pushed, the GitHub Actions workflow makes its slug, builds both parts and uploads them, docgate lists the branch, and its address shows the docs](/overview.gif)

1. A push runs a workflow that builds the public and the private part and uploads both to docgate.
2. docgate swaps the new version in at once.
3. Public pages open directly. Private pages ask for a GitHub login first.
4. Deleting the branch removes its docs.
5. AI tools read the same docs as Markdown through docgate's
   [MCP server](https://cheorges.github.io/docgate/guide/mcp) at `/_mcp`: public pages right away, private pages
   after a GitHub sign-in.
