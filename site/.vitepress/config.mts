import { defineConfig } from 'vitepress';
import llmstxt from 'vitepress-plugin-llms';

export default defineConfig({
  title: 'docgate',
  description:
    'Serves the VitePress docs of a repository per branch, with a public part and a private part behind a GitHub login.',
  lang: 'en',
  // Writes llms.txt and a Markdown copy of every page, which docgate's MCP tools read.
  vite: { plugins: [llmstxt()] },
  cleanUrls: true,
  // The deploy workflow sets base on the command line, after this file is read, so the icon's
  // address is built from the final base here.
  transformHead: ({ siteConfig }) => [
    ['link', { rel: 'icon', type: 'image/svg+xml', href: `${siteConfig.site.base}favicon.svg` }],
  ],
  themeConfig: {
    logo: { src: '/logo.svg', alt: '' },
    nav: [
      { text: 'Getting started', link: '/guide/getting-started' },
      { text: 'Configuration', link: '/guide/configuration' },
      { text: 'GitHub Actions', link: '/guide/github-actions' },
      { text: 'MCP', link: '/guide/mcp' },
      { text: 'Markdown', link: '/guide/markdown' },
      { text: 'API reference', link: '/guide/api' },
    ],
    sidebar: [
      {
        text: 'Guide',
        items: [
          { text: 'Getting started', link: '/guide/getting-started' },
          { text: 'Try it locally', link: '/guide/demo' },
          { text: 'Configuration', link: '/guide/configuration' },
          { text: 'Deploying with GitHub Actions', link: '/guide/github-actions' },
          { text: 'Docs for AI tools (MCP)', link: '/guide/mcp' },
          { text: 'Markdown best practices', link: '/guide/markdown' },
          { text: 'API reference', link: '/guide/api' },
        ],
      },
    ],
    socialLinks: [
      { icon: 'github', link: 'https://github.com/cheorges/docgate', ariaLabel: 'docgate on GitHub' },
    ],
    footer: { message: 'MIT licensed' },
    search: { provider: 'local' },
  },
});
