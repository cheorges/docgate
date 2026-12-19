// The theme of the demo docs: the default theme in docgate's colours and typeface, with a login
// button in the nav (a logout button in the private part).
import DefaultTheme from 'vitepress/theme';
import { h } from 'vue';
import LoginButton from './LoginButton.vue';
import '@fontsource/bricolage-grotesque/800.css';
import './style.css';

export default {
  extends: DefaultTheme,
  Layout: () =>
    h(DefaultTheme.Layout, null, {
      'nav-bar-content-after': () => h(LoginButton),
      'nav-screen-content-after': () => h(LoginButton, { screen: true }),
    }),
};
