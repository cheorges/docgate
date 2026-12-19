import { defineConfig } from 'vitepress';
import llmstxt from 'vitepress-plugin-llms';

// docgate builds this part with the base /<branch>/public/; leave base unset.
export default defineConfig({
  title: 'Demo docs',
  description: 'Template docs for docgate: the public part.',
  lang: 'en',
  cleanUrls: true,
  // Writes llms.txt and a Markdown copy of every page for docgate's MCP tools.
  vite: { plugins: [llmstxt()] },
  themeConfig: {
    // The other part is another build; target _self makes the browser load it.
    nav: [{ text: 'Internal docs', link: '/../private/', target: '_self' }],
    sidebar: [{ text: 'Guide', items: [ { text: 'Getting around', link: '/guide/getting-around' }, { text: 'Ask Claude', link: '/guide/ask-claude' }, { text: 'For AI tools', link: '/guide/for-ai-tools' } ] }],
    search: { provider: 'local' },
  },
});
