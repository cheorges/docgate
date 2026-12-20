// The theme of the demo docs: the default theme in docgate's colours and typeface, with a login
// button in the nav of the public part and the user menu in the private part. The small-screen
// menu keeps a plain login or logout button.
import DefaultTheme from 'vitepress/theme';
import { h } from 'vue';
import LoginButton from './LoginButton.vue';
import NavAccount from './NavAccount.vue';
import '@fontsource/bricolage-grotesque/800.css';
import './style.css';

export default {
  extends: DefaultTheme,
  Layout: () =>
    h(DefaultTheme.Layout, null, {
      'nav-bar-content-after': () => h(NavAccount),
      'nav-screen-content-after': () => h(LoginButton, { screen: true }),
    }),
};
