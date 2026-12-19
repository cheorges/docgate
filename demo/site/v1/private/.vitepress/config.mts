import { defineConfig } from 'vitepress';
import llmstxt from 'vitepress-plugin-llms';
import { fileURLToPath } from 'node:url';
import vitepressPackage from 'vitepress/package.json' with { type: 'json' };
import { privateConfig } from '../../../shared/config.ts';

// The pages live in content/private/, the settings in shared/config.ts. This file only names the
// VitePress version of this project. docgate builds it with the base /<branch>/private/; leave base unset.
export default defineConfig(
  privateConfig({
    vitepressVersion: vitepressPackage.version,
    nodeModules: fileURLToPath(new URL('../../node_modules', import.meta.url)),
    // Writes llms.txt and a Markdown copy of every page for docgate's MCP tools.
    plugins: [llmstxt()],
  }) as any,
);
