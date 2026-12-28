<script setup>
// The account corner of the nav: in the public part the button that opens the private part, in
// the private part the user menu with the profile picture and "Log out".
import { computed } from 'vue';
import { useData } from 'vitepress';
import LoginButton from './LoginButton.vue';
import UserMenu from './UserMenu.vue';

const { site } = useData();
const inPrivate = computed(() => site.value.base.endsWith('/private/'));
</script>

<template>
  <UserMenu v-if="inPrivate" />
  <LoginButton v-else />
</template>
