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

## Documentation

The guide lives in [`site/`](site) and is itself a VitePress site:

- [Getting started](site/guide/getting-started.md): the GitHub OAuth App, then
  [`scripts/install.sh`](scripts/install.sh) sets up and starts docgate with
  [`examples/compose.yaml`](examples/compose.yaml); [`examples/env.example`](examples/env.example) lists its
  settings for a setup by hand.
- [Configuration](site/guide/configuration.md): every setting, the addresses and the logs.
- [Deploying with GitHub Actions](site/guide/github-actions.md): the workflow that publishes and removes
  the docs of each branch. The workflow itself is [`examples/deploy-docs.yml`](examples/deploy-docs.yml).

## Image

`ghcr.io/cheorges/docgate` is built for `linux/amd64` and `linux/arm64`.

| Tag | From |
|---|---|
| `latest` | every push to `main` |
| `1.2.3`, `1.2` | the tag `v1.2.3` |

GitHub may create the package as private on its first publish; then set it to public once under the
package's *Package settings → Change visibility*, so servers can pull it without credentials.

## Development

```bash
go vet ./... && go test -race -count=3 -timeout 240s ./...
docker build -t docgate:smoke .
scripts/smoke-test.sh docgate:smoke
cd site && npm ci && npx vitepress dev
scripts/overview/render.sh  # renders site/public/overview.gif from scripts/overview/overview.html
```

The smoke test starts the image with a fresh volume, uploads a site and checks the public part, the
redirect of the private part to the login and the log.

## License

MIT, see [LICENSE](LICENSE).
