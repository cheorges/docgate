---
layout: home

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
      link: /guide/getting-started
    - theme: alt
      text: Deploy with GitHub Actions
      link: /guide/github-actions

features:
  - title: Review docs before you merge
    details: Every branch gets its own address, so reviewers read the docs of an open pull request. Deleting the branch removes them.
  - title: Open to all, or only to your team
    details: Each branch has a public and a private part. The private part needs a GitHub login, and you decide who gets in.
  - title: Online seconds after a push
    details: Your repository builds the docs and sends them to docgate. Readers see the new version at once, never half of it.
  - title: Runs on your own server
    details: One Docker container next to your other services. It builds nothing; it stores and serves what your repository sends.
---

## How it works

docgate serves the [VitePress](https://vitepress.dev) docs of one GitHub repository.

![A new branch is pushed, the GitHub Actions workflow makes its slug, builds both parts and uploads them, docgate lists the branch, and its address shows the docs](/overview.gif)

1. A push runs a workflow that builds the public and the private part and uploads both to docgate.
2. docgate swaps the new version in at once.
3. Public pages open directly. Private pages ask for a GitHub login first.
4. Deleting the branch removes its docs.
