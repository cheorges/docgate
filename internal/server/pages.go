package server

import (
	"html/template"
	"net/http"
)

// brandStyle is the look docgate's own pages share: /_info, the 404 page and the login pages. docgate's
// brand exists only in light, so the pages stay light in a browser's dark mode too.
const brandStyle = `:root { color-scheme: light; --brand: #b8301f; --muted: #6b7280; --line: #e5e7eb; }
body { font-family: system-ui, sans-serif; max-width: 36rem; margin: 4rem auto; padding: 0 1rem; line-height: 1.5; }
header { text-align: center; }
header svg { width: 72px; height: 72px; }
h1 { margin: .5rem 0 0; font-size: 2rem; }
.tagline { margin: .25rem 0 2rem; color: var(--muted); }
nav { margin-top: 2rem; text-align: center; }
nav a { color: var(--brand); text-decoration: none; margin: 0 .6rem; font-weight: 500; }
nav a:hover { text-decoration: underline; }
`

var notFoundTemplate = template.Must(template.New("notFound").Parse(`<!DOCTYPE html>
<html lang="en">
<head>
<meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1">
<title>Page not found · docgate</title>
<style>
` + brandStyle + `main { text-align: center; padding: 1.5rem 0; border-top: 1px solid var(--line); border-bottom: 1px solid var(--line); }
.code { margin: 0; font-size: 4.5rem; font-weight: 700; line-height: 1.1; color: var(--brand); font-variant-numeric: tabular-nums; }
.joke { margin: .5rem 0; font-size: 1.25rem; font-weight: 600; }
.hint { margin: 0; color: var(--muted); }
</style>
</head>
<body>
<header>
{{.Logo}}
<h1>docgate</h1>
<p class="tagline">Docs for every branch, open to all or only to your team.</p>
</header>
<main>
<p class="code">404</p>
<p class="joke">The gate is open. There is just nothing behind it.</p>
<p class="hint">No docs live at this address. They may not be uploaded yet, or the address has a typo.</p>
</main>
<nav>
<a href="/_info">About docgate</a>
</nav>
</body>
</html>
`))

// pageTemplate is the page docgate shows when a login cannot go on: refused, failed or
// cancelled. It wears the brand like the 404 page, with the reason in the middle.
var pageTemplate = template.Must(template.New("page").Parse(`<!DOCTYPE html>
<html lang="en">
<head>
<meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1">
<title>{{.Title}} · docgate</title>
<style>
` + brandStyle + `main { text-align: center; padding: 1.5rem 0; border-top: 1px solid var(--line); border-bottom: 1px solid var(--line); }
h2 { margin: 0 0 .5rem; font-size: 1.5rem; color: var(--brand); }
main p { margin: .5rem 0; }
.account { display: inline-block; margin-top: 1rem; padding: .75rem 1.25rem; border: 1px solid var(--line); border-radius: .5rem; text-align: left; }
.account dl { display: grid; grid-template-columns: max-content 1fr; gap: .2rem 1rem; margin: 0; }
.account dt { color: var(--muted); }
.account dd { margin: 0; font-weight: 600; font-variant-numeric: tabular-nums; }
.hint { color: var(--muted); }
</style>
</head>
<body>
<header>
{{.Logo}}
<h1>docgate</h1>
<p class="tagline">Docs for every branch, open to all or only to your team.</p>
</header>
<main>
<h2>{{.Title}}</h2>
<p>{{.Text}}</p>
{{- if .Account}}
<div class="account"><dl>
<dt>GitHub account</dt><dd>{{.Account.Login}}</dd>
<dt>Account number</dt><dd>{{.Account.ID}}</dd>
</dl></div>
<p class="hint">Send this number to the person who runs this documentation to be let in.</p>
{{- end}}
</main>
<nav>
<a href="{{.Link}}">{{.LinkText}}</a>
{{- if .SwitchLink}} &middot;
<a href="{{.SwitchLink}}">Log in with another GitHub account</a>
{{- end}}
</nav>
</body>
</html>
`))

// renderNotFound answers 404 with docgate's own page: logo, name and a link to /_info.
func renderNotFound(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "private, no-store")
	w.WriteHeader(http.StatusNotFound)
	data := struct{ Logo template.HTML }{template.HTML(logoSVG)} // embedded at build time, not user input
	_ = notFoundTemplate.Execute(w, data)                        // the status is sent; a failed write has no one left to tell
}

type page struct {
	Title, Text, Link, LinkText string
	Account                     *gitHubUser
	// SwitchLink, if set, starts a login that lets the person pick another GitHub account.
	SwitchLink string
}

func renderPage(w http.ResponseWriter, status int, p page) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "private, no-store")
	w.WriteHeader(status)
	data := struct {
		page
		Logo template.HTML
	}{p, template.HTML(logoSVG)} // the logo is embedded at build time, not user input
	_ = pageTemplate.Execute(w, data) // the status is sent; a failed write has no one left to tell
}
