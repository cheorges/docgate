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

**[cheorges.github.io/docgate](https://cheorges.github.io/docgate/)**: getting started, configuration and
deploying with GitHub Actions.

## License

MIT, see [LICENSE](LICENSE).
