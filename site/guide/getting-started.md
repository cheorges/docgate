# Getting started

You need a server with Docker and a domain of its own for the docs, e.g. `docs.example.org`. docgate serves plain
HTTP on port 8080; put a reverse proxy with HTTPS in front of it.

## 1. Create a GitHub OAuth App

Open [github.com/settings/applications/new](https://github.com/settings/applications/new) (for an organisation:
*Settings → Developer settings → OAuth Apps*) and fill in:

| Field | Value |
|---|---|
| Application name | e.g. `Project docs` |
| Homepage URL | `https://docs.example.org` |
| Authorization callback URL | `https://docs.example.org/_auth/callback` |

Register the app, note the *Client ID* and generate a client secret. docgate needs no scopes.

## 2. Start docgate

On the server:

```bash
curl -fsSLO https://raw.githubusercontent.com/cheorges/docgate/main/scripts/install.sh
bash install.sh
```

The script:

1. checks that Docker, Docker Compose and curl are installed
2. creates the folder `docgate` with the
   [Compose file](https://github.com/cheorges/docgate/blob/main/examples/compose.yaml)
3. asks for the docs address, the Client ID and secret, and the GitHub user names allowed into the private part
4. looks up their GitHub account numbers
5. writes `.env` with your answers and two random secrets, readable only by you (an existing `.env` is kept)
6. starts docgate and waits until it answers
7. prints the two commands that connect a repository, see [Deploying with GitHub Actions](./github-actions)

::: tip Without questions
Set `PUBLIC_URL`, `GITHUB_CLIENT_ID`, `GITHUB_CLIENT_SECRET` and `ALLOWED_GITHUB_NAMES` beforehand, and the
script asks nothing.
:::

docgate listens on `127.0.0.1:8080`; `DOCGATE_PORT` changes the port. If a setting is wrong, docgate does not
start and `docker compose logs docs` says why. All settings: [Configuration](./configuration).

::: tip Data folder
docgate runs as UID 65532 and must own `/data`. The named volume handles that. For a host folder instead:

```bash
sudo mkdir -p /srv/docs-data && sudo chown 65532:65532 /srv/docs-data
```
:::

## 3. Put HTTPS in front

docgate does not speak TLS. A reverse proxy on the same server takes HTTPS for your domain and forwards it to
`127.0.0.1:8080`. HTTPS is required: the login cookie is marked secure, and over plain HTTP the browser drops it,
so the login would end on the login page again. docgate therefore refuses to start with an `http://` address,
except for `localhost` while you try it out.

With [Caddy](https://caddyserver.com), which fetches the certificate itself, the whole `Caddyfile` is:

```text
docs.example.org {
	reverse_proxy 127.0.0.1:8080
}
```

With nginx, raise the upload limit: its default of 1 MB refuses every deploy with `413`. The value must be at
least `MAX_UPLOAD_BYTES` (200 MB by default).

```nginx
server {
    listen 443 ssl;
    server_name docs.example.org;
    ssl_certificate     /etc/letsencrypt/live/docs.example.org/fullchain.pem;
    ssl_certificate_key /etc/letsencrypt/live/docs.example.org/privkey.pem;

    client_max_body_size 200m;

    location / {
        proxy_pass http://127.0.0.1:8080;
        proxy_set_header Host $host;
    }
}
```

If the proxy runs in Docker itself, drop `ports` from `compose.yaml`, put both containers on one network and
forward to `docs:8080`.

## 4. Check it

```bash
curl -i http://127.0.0.1:8080/_health
```

`200` means docgate runs. Open `https://docs.example.org/_info` to check the proxy. Until the first upload of `main`, the start page shows docgate's 404 page. Next:
[Deploying with GitHub Actions](./github-actions).

## Docs for AI tools

The instance also serves its docs over MCP at `https://docs.example.org/_mcp`, for Claude Code and other AI tools:
listing, reading and searching pages, the private part after a GitHub sign-in. Install the Claude Code plugin and
give it that address:

```bash
claude plugin marketplace add cheorges/docgate
claude plugin install docgate@docgate
```

The docs need Markdown copies of their pages for this; see [Docs for AI tools (MCP)](./mcp).

## Letting people in later

Access depends on the GitHub account number, not the user name: renaming an account keeps access, taking over an
old name does not grant it. Find a number:

```bash
gh api users/<name> --jq .id
```

Add `<number>:<name>` to `ALLOWED_USERS` in `.env` (comma separated) and restart:

```bash
docker compose up -d
```

Someone who is not on the list sees their account number after logging in and can send it to you.

## Updating

`latest` follows the main branch of docgate; `1.2.3`, `1.2` and `1` follow releases. Update with:

```bash
docker compose pull && docker compose up -d
```

The docs in the volume stay.
