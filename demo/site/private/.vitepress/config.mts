import { defineConfig } from 'vitepress';
import llmstxt from 'vitepress-plugin-llms';

// docgate builds this part with the base /<branch>/private/; leave base unset.
export default defineConfig({
  title: 'Demo docs (internal)',
  description: 'Template docs for docgate: the private part.',
  lang: 'en',
  cleanUrls: true,
  // Writes llms.txt and a Markdown copy of every page for docgate's MCP tools.
  vite: { plugins: [llmstxt()] },
  themeConfig: {
    // The other part is another build; target _self makes the browser load it.
    nav: [{ text: 'Public docs', link: '/../public/', target: '_self' }],
    sidebar: [{ text: 'Operations', items: [ { text: 'Release checklist', link: '/operations/release' }, { text: 'On-call', link: '/operations/on-call' } ] }],
    search: { provider: 'local' },
  },
});
