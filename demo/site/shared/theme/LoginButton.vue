<script setup>
// In the public part the button opens the private part, and docgate asks for the GitHub login
// first. In the private part it logs out. Both parts are separate builds: the address of the
// other part comes from the base docgate builds with, /<branch>/public/ or /<branch>/private/.
import { computed } from 'vue';
import { useData } from 'vitepress';

defineProps({ screen: Boolean });

const { site, localeIndex } = useData();
const german = computed(() => localeIndex.value === 'de');
const inPrivate = computed(() => site.value.base.endsWith('/private/'));
const href = computed(() => {
  if (inPrivate.value) return '/_auth/logout';
  const base = site.value.base;
  const privateBase = base.endsWith('/public/') ? base.slice(0, -'public/'.length) + 'private/' : '/private/';
  return privateBase + (german.value ? 'de/' : '');
});
const label = computed(() =>
  inPrivate.value ? (german.value ? 'Abmelden' : 'Log out') : german.value ? 'Anmelden' : 'Log in',
);
</script>

<template>
  <a class="demo-login" :class="{ screen }" :href="href" target="_self">{{ label }}</a>
</template>
