package server

import (
	_ "embed"
	"html/template"
	"net/http"
)

// BuildInfo describes the running build. The release build sets it from the image's version
// tag and commit; a local build leaves it empty.
type BuildInfo struct {
	Version, Commit, Date string
}

//go:embed logo.svg
var logoSVG string

var infoTemplate = template.Must(template.New("info").Parse(`<!DOCTYPE html>
<html lang="en">
<head>
<meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1">
<title>docgate</title>
<style>
` + brandStyle + `dl { display: grid; grid-template-columns: max-content 1fr; gap: .4rem 1.5rem; margin: 0; padding: 1rem 0;
     border-top: 1px solid var(--line); border-bottom: 1px solid var(--line); }
dt { color: var(--muted); }
dd { margin: 0; font-variant-numeric: tabular-nums; }
</style>
</head>
<body>
<header>
{{.Logo}}
<h1>docgate</h1>
<p class="tagline">Docs for every branch, open to all or only to your team.</p>
</header>
<dl>
<dt>Version</dt><dd><strong>{{.Version}}</strong></dd>
{{- if .Commit}}
<dt>Commit</dt><dd><code>{{.Commit}}</code></dd>
{{- end}}
{{- if .Date}}
<dt>Built</dt><dd>{{.Date}}</dd>
{{- end}}
<dt>MCP</dt><dd><code>{{.MCP}}</code></dd>
</dl>
<nav>
<a href="https://github.com/cheorges/docgate">GitHub</a> &middot;
<a href="https://cheorges.github.io/docgate/">Documentation</a>
</nav>
</body>
</html>
`))

// shortCommit is the length a commit hash is shown in.
const shortCommit = 7

// info answers /_info with the build's version and links to the code and the guide.
func (s *server) info(w http.ResponseWriter, _ *http.Request) {
	data := struct {
		Logo                       template.HTML
		Version, Commit, Date, MCP string
	}{
		Logo:    template.HTML(logoSVG), // embedded at build time, not user input
		Version: s.build.Version,
		Commit:  s.build.Commit,
		Date:    s.build.Date,
		MCP:     s.cfg.PublicURL + "/_mcp",
	}
	if data.Version == "" {
		data.Version = "dev"
	}
	if len(data.Commit) > shortCommit {
		data.Commit = data.Commit[:shortCommit]
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	_ = infoTemplate.Execute(w, data) // the status is sent; a failed write has no one left to tell
}
