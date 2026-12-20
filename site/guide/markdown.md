# Pages and links

How to write the pages, so they read well in the browser and through the [MCP server](./mcp). The
[local demo](https://github.com/cheorges/docgate#try-it-locally) follows these practices.

## Pages

- One topic per page, with one `# ` heading that names it. The heading is the page title in `list_pages` and in
  search results, and search ranks words in headings higher.
- A `description` in the front matter goes into `llms.txt`.
- Write content as Markdown text. For content a Vue component renders, add a plain-text version in `<llm-only>`;
  browser-only parts go into `<llm-exclude>`.
- Private pages go into the private folder. Each part has its own pages, search index and assets.

## Links between the parts

- Link to the other part with a path relative to the base and `target: '_self'`:

  ```ts
  nav: [{ text: 'Internal docs', link: '/../private/', target: '_self' }],
  ```

- Log out with plain HTML in a page: `<a href="/_auth/logout" target="_self">Log out</a>`.
