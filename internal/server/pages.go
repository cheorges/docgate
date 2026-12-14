package server

import (
	"html/template"
	"net/http"
)

var pageTemplate = template.Must(template.New("page").Parse(`<!DOCTYPE html>
<html lang="en">
<head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1"><title>{{.Title}}</title></head>
<body style="font-family: system-ui, sans-serif; max-width: 36rem; margin: 4rem auto; padding: 0 1rem; line-height: 1.5">
<h1>{{.Title}}</h1>
<p>{{.Text}}</p>
{{if .Account}}<p>GitHub account: <strong>{{.Account.Login}}</strong>, account number <strong>{{.Account.ID}}</strong>.<br>
Send this number to the person who runs this documentation to be let in.</p>{{end}}
{{if .SwitchLink}}<p><a href="{{.SwitchLink}}">Log in with another GitHub account</a></p>{{end}}
<p><a href="{{.Link}}">{{.LinkText}}</a></p>
</body>
</html>
`))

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
	_ = pageTemplate.Execute(w, p) // the status is sent; a failed write has no one left to tell
}
