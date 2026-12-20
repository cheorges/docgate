<script setup lang="ts">
// The user menu of examples/user-menu/UserMenu.vue, with German labels for the demo's /de/ pages.
// Shows the profile picture of whoever is logged in; a click on it opens a menu with picture,
// name and "Log out". Without docgate behind the page /_auth/me does not answer and the menu
// stays hidden.
import { computed, onBeforeUnmount, onMounted, ref } from 'vue';
import { useData } from 'vitepress';

const { localeIndex } = useData();
const german = computed(() => localeIndex.value === 'de');

interface User {
  id: number;
  login: string;
  avatar_url: string;
}

const user = ref<User | null>(null);

// Asks GitHub for the picture in the size shown. The address may carry a query already (?v=4).
function sized(src: string, px: number): string {
  const url = new URL(src);
  url.searchParams.set('s', String(px));
  return url.toString();
}
const open = ref(false);
const root = ref<HTMLElement | null>(null);
const trigger = ref<HTMLButtonElement | null>(null);

function onPointerDown(event: PointerEvent) {
  if (open.value && !root.value?.contains(event.target as Node)) open.value = false;
}

function onKeydown(event: KeyboardEvent) {
  if (event.key === 'Escape' && open.value) {
    open.value = false;
    trigger.value?.focus();
  }
}

onMounted(async () => {
  document.addEventListener('pointerdown', onPointerDown);
  document.addEventListener('keydown', onKeydown);
  try {
    const res = await fetch('/_auth/me', { credentials: 'same-origin' });
    if (res.ok) user.value = await res.json();
  } catch {
    // no docgate behind the page: the menu stays hidden
  }
});

onBeforeUnmount(() => {
  document.removeEventListener('pointerdown', onPointerDown);
  document.removeEventListener('keydown', onKeydown);
});
</script>

<template>
  <div v-if="user" ref="root" class="user-menu">
    <button
      ref="trigger"
      type="button"
      class="trigger"
      aria-haspopup="menu"
      :aria-expanded="open"
      :aria-label="`${german ? 'Konto' : 'Account'} ${user.login}`"
      @click="open = !open"
    >
      <img :src="sized(user.avatar_url, 64)" alt="" width="28" height="28" />
    </button>
    <div v-if="open" class="panel" role="menu">
      <div class="who">
        <img :src="sized(user.avatar_url, 96)" alt="" width="40" height="40" />
        <span class="login">{{ user.login }}</span>
      </div>
      <a class="logout" href="/_auth/logout" target="_self" role="menuitem">{{ german ? 'Abmelden' : 'Log out' }}</a>
    </div>
  </div>
</template>

<style scoped>
.user-menu {
  position: relative;
  display: flex;
  align-items: center;
  margin-left: 12px;
}

.trigger {
  display: flex;
  padding: 0;
  border: 2px solid transparent;
  border-radius: 50%;
  cursor: pointer;
  transition: border-color 0.2s;
}

.trigger:hover,
.trigger[aria-expanded='true'] {
  border-color: var(--vp-c-brand-1);
}

.trigger img,
.who img {
  border-radius: 50%;
}

.panel {
  position: absolute;
  top: calc(100% + 8px);
  right: 0;
  z-index: 100;
  min-width: 200px;
  border: 1px solid var(--vp-c-divider);
  border-radius: 12px;
  background: var(--vp-c-bg-elv);
  box-shadow: var(--vp-shadow-3);
}

.who {
  display: flex;
  align-items: center;
  gap: 12px;
  padding: 12px 16px;
  border-bottom: 1px solid var(--vp-c-divider);
}

.login {
  font-weight: 600;
  color: var(--vp-c-text-1);
}

.logout {
  display: block;
  padding: 10px 16px;
  font-size: 14px;
  color: var(--vp-c-text-2);
  border-radius: 0 0 12px 12px;
}

.logout:hover {
  color: var(--vp-c-brand-1);
  background: var(--vp-c-default-soft);
}
</style>
