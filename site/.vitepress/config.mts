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
      {
        text: 'Setup',
        items: [
          { text: 'Install on a server', link: '/guide/getting-started' },
          { text: 'Configuration', link: '/guide/configuration' },
          { text: 'GitHub Actions', link: '/guide/github-actions' },
        ],
      },
      { text: 'AI integration', link: '/guide/mcp' },
      { text: 'Writing docs', link: '/guide/project-setup' },
      { text: 'Reference', link: '/guide/api' },
    ],
    sidebar: [
      {
        text: 'Setup',
        items: [
          { text: 'Install on a server', link: '/guide/getting-started' },
          { text: 'Configuration', link: '/guide/configuration' },
          { text: 'GitHub Actions', link: '/guide/github-actions' },
        ],
      },
      { text: 'AI integration', items: [{ text: 'MCP server', link: '/guide/mcp' }] },
      {
        text: 'Writing docs',
        items: [
          { text: 'Project setup', link: '/guide/project-setup' },
          { text: 'Pages and links', link: '/guide/markdown' },
          { text: 'User menu', link: '/guide/user-menu' },
        ],
      },
      { text: 'Reference', items: [{ text: 'HTTP API', link: '/guide/api' }] },
    ],
    socialLinks: [
      { icon: 'github', link: 'https://github.com/cheorges/docgate', ariaLabel: 'docgate on GitHub' },
    ],
    footer: { message: 'MIT licensed' },
    search: { provider: 'local' },
  },
});
