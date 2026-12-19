# Configuration

docgate reads its settings from environment variables at start, checks all of them and logs every setting that
needs a fix before it runs.

## Settings

| Variable | Required | Default | Meaning |
|---|---|---|---|
| `PUBLIC_URL` | yes | | Address of the installation, e.g. `https://docs.example.org`. An `https` address; `http` works for `localhost` |
| `OAUTH_CALLBACK_URL` | no | `PUBLIC_URL` + `/_auth/callback` | Callback address registered in the OAuth App. Same rule as `PUBLIC_URL` |
| `GITHUB_CLIENT_ID` | yes | | Client ID of the OAuth App |
| `GITHUB_CLIENT_SECRET` | yes | | Client secret of the OAuth App |
| `ALLOWED_USERS` | yes | | GitHub accounts allowed into the private part, `<number>:<name>`, comma separated. The number decides; the name is optional |
| `SESSION_SECRET` | yes | | Key that signs the login cookies, at least 32 bytes |
| `DEPLOY_TOKEN` | yes | | Token for uploads, at least 32 characters |
| `DEFAULT_BRANCH` | no | `main` | Slug the start page `/` leads to |
| `SESSION_TTL` | no | `168h` | How long a login lasts, e.g. `24h` |
| `MAX_UPLOAD_BYTES` | no | `200000000` | Largest upload |
| `MAX_EXTRACTED_BYTES` | no | `1000000000` | Largest upload once unpacked |
| `MAX_FILES` | no | `20000` | Most files and folders per upload |
| `MAX_SITES` | no | `50` | Most branches at the same time |
| `LISTEN_ADDR` | no | `:8080` | Address inside the container |
| `DATA_DIR` | no | `/data` | Where the docs are kept |
| `MCP_CLIENTS` | no | Claude Code's client address | MCP clients that may sign in to read the private part, as the https addresses they identify with, comma separated. See [MCP](./mcp#sign-in-for-the-private-part) |
| `GITHUB_URL`, `GITHUB_API_URL` | no | `https://github.com`, `https://api.github.com` | GitHub's login and API. Other addresses work when `PUBLIC_URL` is a `localhost` address, e.g. for the [local demo](https://github.com/cheorges/docgate#try-it-locally) |

Sizes are in bytes.

## Addresses

| Path | What |
|---|---|
| `/` | redirects to `/<DEFAULT_BRANCH>/public/` |
| `/<slug>/public/...` | public part of a branch |
| `/<slug>/private/...` | private part of a branch, after the GitHub login |
| `/_auth/login`, `/_auth/callback`, `/_auth/logout` | GitHub login |
| `/_auth/me` | who is logged in, for a [user menu](./markdown#user-menu-in-the-private-part) |
| `/_api/v1/sites` | `GET`: branches with the time of their last upload |
| `/_api/v1/sites/<slug>` | `PUT`: upload a branch, `DELETE`: remove it |
| `/_health` | health check |
| `/_info` | version, commit, build date and MCP address, links to the code and this guide |
| `/_mcp` | the docs for AI tools, see [MCP](./mcp) |

Paths starting with `_` belong to docgate; slugs start with a letter or a digit. Every endpoint with its answers: [HTTP API](./api).

## Logs

JSON lines on standard output, readable with `docker compose logs docs`:

| Message | Fields |
|---|---|
| `request` | `method`, `path`, `status`, `bytes`, `duration_ms` |
| `upload` | `slug`, `bytes`, `result` (`created`, `replaced`, `rejected`, `failed`), `reason` when rejected, `error` when failed |
| `delete` | `slug`, `result` (`deleted`, `not found`, `rejected`, `failed`), `error` when failed |
| `login` | `result` (`allowed`, `refused`, `rejected`, `cancelled`, `failed`), `github_id`, `github_login` |
| `mcp tool` | `tool`, `branch`, `area`, `hits`, `github_id` when signed in |
| `mcp authorize` | `client`, `github_id`, `result` (`allowed`, `denied`, `rejected`) |
| `mcp token` | `grant`, `client`, `github_id`, `result` (`issued`, `refused`) |

Logs keep to these fields: tokens, cookies, OAuth codes, search words and query strings stay out of them, and so do
health checks.
