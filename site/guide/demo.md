# Try it locally

The demo runs docgate on your computer with template docs and a GitHub mock for the login. It needs Docker.

```bash
git clone https://github.com/cheorges/docgate && cd docgate
demo/run-demo.sh
```

The script builds docgate and the mock, builds the docs in `demo/site` and uploads them as the branch `main`:

| Address | What |
|---|---|
| `http://localhost:8080/` | the public part |
| `http://localhost:8080/main/private/` | the private part, after the login |

At login, docgate sends you to the GitHub mock on `localhost:8081`. It offers two accounts: **demo-reader** reads the private part, **demo-visitor** gets docgate's page
with its account number.

## With Claude Code

```bash
claude mcp add --transport http docgate-demo http://localhost:8080/_mcp
```

For the private part, run `/mcp`, pick `docgate-demo`, choose **Authenticate**, sign in as demo-reader and allow
access. More: [Docs for AI tools (MCP)](./mcp).

## Your own docs

`demo/site` follows the [Markdown best practices](./markdown); copy it to start the docs of your project. After a
change, `demo/run-demo.sh` uploads the new version.

## Stop

```bash
demo/run-demo.sh stop
```

This removes the containers, the uploaded docs and the demo's secrets.
