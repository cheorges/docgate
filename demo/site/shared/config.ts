// The configuration of the demo docs, shared by both VitePress versions. v1/ and v2/ each hold a
// thin config that calls publicConfig() or privateConfig() with its own VitePress version.
//
// docgate builds each part with the base /<branch>/<part>/ and its own outDir, both on the command
// line (demo/publish.mjs, the deploy workflow of a real project); do not set them here.

import { join } from 'node:path';
import { fileURLToPath } from 'node:url';

export interface DemoOptions {
  /** Exact VitePress version, shown in the footer. */
  vitepressVersion: string;
  /** The node_modules folder of the calling project (v1/ or v2/). */
  nodeModules: string;
  /** Vite plugins of the calling project, such as vitepress-plugin-llms. */
  plugins: unknown[];
}

type Lang = 'en' | 'de';
type Part = 'public' | 'private';

const repoRoot = fileURLToPath(new URL('..', import.meta.url));

// The pages and the theme live outside the projects. Vite resolves a bare import such as `vue`
// from the importing file, and content/ and shared/ have no node_modules: point at the project's.
function sharedVite(o: DemoOptions) {
  return {
    plugins: o.plugins,
    resolve: {
      alias: {
        vue: join(o.nodeModules, 'vue'),
        '@fontsource': join(o.nodeModules, '@fontsource'),
      },
    },
    // The dev server serves only allowed folders; content/ and shared/ sit outside the project.
    server: { fs: { allow: [repoRoot] } },
  };
}

// The menu entries are made up; their pages hold placeholder text.
const menus: Record<Part, { text: string; page: string }[]> = {
  public: [
    { text: 'Lorem ipsum', page: 'lorem' },
    { text: 'Dolor sit amet', page: 'dolor' },
  ],
  private: [
    { text: 'Consectetur', page: 'consectetur' },
    { text: 'Adipiscing elit', page: 'adipiscing' },
  ],
};

const labels = {
  en: {
    internal: 'docgate · internal', builtWith: 'Demo of docgate, built with', outline: 'On this page',
    prev: 'Previous page', next: 'Next page', appearance: 'Appearance', toLight: 'Switch to the light theme',
    toDark: 'Switch to the dark theme', menu: 'Menu', top: 'Back to top', language: 'Change language',
  },
  de: {
    internal: 'docgate · intern', builtWith: 'Demo von docgate, gebaut mit', outline: 'Auf dieser Seite',
    prev: 'Vorherige Seite', next: 'Nächste Seite', appearance: 'Darstellung',
    toLight: 'Zum hellen Design wechseln', toDark: 'Zum dunklen Design wechseln', menu: 'Menü',
    top: 'Nach oben', language: 'Sprache wechseln',
  },
};

function theme(o: DemoOptions, part: Part, lang: Lang) {
  const l = labels[lang];
  const p = lang === 'de' ? '/de' : '';
  return {
    siteTitle: part === 'public' ? 'docgate' : l.internal,
    nav: menus[part].map((m) => ({ text: m.text, link: `${p}/${m.page}` })),
    footer: { message: `${l.builtWith} <a href="https://vitepress.dev/">VitePress</a> ${o.vitepressVersion}` },
    outline: { label: l.outline },
    docFooter: { prev: l.prev, next: l.next },
    darkModeSwitchLabel: l.appearance,
    lightModeSwitchTitle: l.toLight,
    darkModeSwitchTitle: l.toDark,
    sidebarMenuLabel: l.menu,
    returnToTopLabel: l.top,
    langMenuLabel: l.language,
  };
}

function site(o: DemoOptions, part: Part) {
  return {
    title: 'docgate',
    description: 'A demo of docgate, built with VitePress.',
    lang: 'en-US',
    srcDir: join(repoRoot, 'content', part),
    cleanUrls: true,
    appearance: true,
    // The private part takes its own colours: the class is set before the page is painted, so
    // the public colours never flash. The theme's style.css holds both palettes.
    head: part === 'private' ? [['script', {}, "document.documentElement.classList.add('docgate-private')"]] : [],
    // head entries do not get the base, which docgate only sets at build time.
    transformHead: ({ siteConfig }: any) => [
      ['link', { rel: 'icon', type: 'image/svg+xml', href: `${siteConfig.site.base}favicon.svg` }],
    ],
    vite: sharedVite(o),
    locales: {
      root: { label: 'English', lang: 'en-US', themeConfig: theme(o, part, 'en') },
      de: {
        label: 'Deutsch',
        lang: 'de-CH',
        link: '/de/',
        description: 'Eine Demo von docgate, gebaut mit VitePress.',
        themeConfig: theme(o, part, 'de'),
      },
    },
    themeConfig: {
      ...theme(o, part, 'en'),
      logo: { src: '/logo.svg', alt: '' },
      search: {
        provider: 'local',
        options: {
          locales: {
            de: {
              translations: {
                button: { buttonText: 'Suchen', buttonAriaLabel: 'Suchen' },
                modal: {
                  noResultsText: 'Keine Treffer für',
                  resetButtonTitle: 'Suche zurücksetzen',
                  footer: { selectText: 'öffnen', navigateText: 'wechseln', closeText: 'schliessen' },
                },
              },
            },
          },
        },
      },
    },
  };
}

export function publicConfig(o: DemoOptions) {
  return site(o, 'public');
}

export function privateConfig(o: DemoOptions) {
  return site(o, 'private');
}
