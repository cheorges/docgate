---
layout: home
title: docgate

hero:
  name: docgate
  text: Doku für jeden Branch, offen für alle oder nur fürs Team
  tagline: Push einen Branch, und seine Doku ist Sekunden später online. Ein Teil ist für alle offen, der andere nur für die Leute, die du bestimmst.
  image:
    src: /logo.svg
    alt: Das Zeichen von docgate, ein Torii
  actions:
    - theme: brand
      text: Erste Schritte
      link: https://cheorges.github.io/docgate/guide/getting-started
    - theme: alt
      text: Mit GitHub Actions ausliefern
      link: https://cheorges.github.io/docgate/guide/github-actions
    - theme: alt
      text: Doku für KI-Werkzeuge
      link: https://cheorges.github.io/docgate/guide/mcp

features:
  - title: Doku prüfen vor dem Merge
    details: Jeder Branch bekommt eine eigene Adresse, so lesen Reviewer die Doku eines offenen Pull Requests. Wird der Branch gelöscht, verschwindet seine Doku.
  - title: Offen für alle oder nur fürs Team
    details: Jeder Branch hat einen öffentlichen und einen privaten Teil. Der private Teil verlangt ein GitHub-Login, und du bestimmst, wer hineinkommt.
  - title: Online Sekunden nach dem Push
    details: Dein Repository baut die Doku und schickt sie an docgate, einen Docker-Container auf deinem eigenen Server. Leser wechseln auf einen Schlag zur vollständigen neuen Version.
  - title: Die Doku von Claude befragen
    details: Ein eingebauter MCP-Server lässt Claude Code und andere KI-Werkzeuge die Doku jedes Branches auflisten, lesen und durchsuchen. Der private Teil öffnet sich nach demselben GitHub-Login wie im Browser.
---

## So funktioniert es

docgate liefert die [VitePress](https://vitepress.dev)-Doku eines GitHub-Repositorys aus.

![Ein neuer Branch wird gepusht, der GitHub-Actions-Workflow bildet seinen Slug, baut beide Teile und lädt sie hoch, docgate listet den Branch, und seine Adresse zeigt die Doku](/overview.gif)

1. Ein Push startet einen Workflow, der den öffentlichen und den privaten Teil baut und beide zu docgate hochlädt.
2. docgate schaltet die neue Version auf einen Schlag um.
3. Öffentliche Seiten öffnen sich direkt. Private Seiten verlangen zuerst ein GitHub-Login.
4. Wird der Branch gelöscht, verschwindet seine Doku.
5. KI-Werkzeuge lesen dieselbe Doku als Markdown über den
   [MCP-Server](https://cheorges.github.io/docgate/guide/mcp) von docgate unter `/_mcp`: öffentliche Seiten sofort,
   private nach einer GitHub-Anmeldung.
