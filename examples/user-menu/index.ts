// private/.vitepress/theme/index.ts: the default theme with the user menu at the right end
// of the navigation bar. Copy UserMenu.vue next to this file.
import { h } from 'vue';
import DefaultTheme from 'vitepress/theme';
import UserMenu from './UserMenu.vue';

export default {
  extends: DefaultTheme,
  Layout: () => h(DefaultTheme.Layout, null, { 'nav-bar-content-after': () => h(UserMenu) }),
};
