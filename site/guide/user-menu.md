# User menu

[`/_auth/me`](./api#get-auth-me) tells a page of the private part who is logged in. This component puts the
GitHub profile picture at the right end of the navigation bar; a click opens a menu with picture, name and a link to log out. Put
both files into `private/.vitepress/theme/`. Without docgate behind the page, in `vitepress dev` or in the public
part, the menu stays hidden. The [local demo](https://github.com/cheorges/docgate#try-it-locally) shows it after the
login as demo-reader.

::: code-group

<<< @/../examples/user-menu/UserMenu.vue

<<< @/../examples/user-menu/index.ts

:::

The picture is the one GitHub reported at the login; sessions from before docgate kept it get GitHub's picture for
the account number. Either way it loads from GitHub's servers, so GitHub learns the reader's address whenever a page
with the menu loads.
