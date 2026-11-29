<script setup lang="ts">
import { computed } from 'vue';
import { safeHttpUrl } from '@/utils/url';

interface Props {
  url: string;
}

const props = defineProps<Props>();

// Only allow HTTP(S) URLs into the iframe src; without this, javascript:,
// data: and other dangerous schemes could execute in the page's origin
// (authenticated DOM-XSS). sandbox restricts the embedded page's
// capabilities even for allowed origins.
const safeSrc = computed(() => safeHttpUrl(props.url) || '');
</script>

<template>
  <div class="h-full">
    <iframe
      v-if="safeSrc"
      id="iframePage"
      class="size-full"
      :src="safeSrc"
      sandbox="allow-scripts allow-same-origin allow-forms allow-popups allow-popups-to-escape-sandbox"
    ></iframe>
    <div v-else class="flex h-full items-center justify-center text-gray-400">
      不支持该链接（仅允许 http/https）
    </div>
  </div>
</template>

<style scoped></style>
