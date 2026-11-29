<script setup lang="ts">
import { computed, onMounted, ref } from 'vue';
import { VueDraggable } from 'vue-draggable-plus';
import type { UploadCustomRequestOptions } from 'naive-ui';
import { useRouteStore } from '@/store/modules/route';
import { getMenuOrder, resetMenuOrder, setMenuOrder } from '@/utils/menu-order';
import { useInterfacePreferences } from '@/composables/useInterfacePreferences';

const routeStore = useRouteStore();
const order = ref<string[]>([]);
const labels = computed(() => Object.fromEntries(routeStore.menus.map(menu => [menu.key, menu.label])));
onMounted(() => {
  const available = routeStore.menus.map(menu => menu.key);
  const saved = getMenuOrder().filter(key => available.includes(key));
  order.value = [...saved, ...available.filter(key => !saved.includes(key))];
});
function save() {
  setMenuOrder(order.value);
  routeStore.refreshMenuOrder();
  window.$message?.success('菜单顺序已保存');
}
function reset() {
  resetMenuOrder();
  order.value = routeStore.menus.map(menu => menu.key);
  routeStore.refreshMenuOrder();
}

const { background, setBackground } = useInterfacePreferences();
const uploading = ref(false);
async function uploadBackground({ file, onFinish, onError }: UploadCustomRequestOptions) {
  if (!file.file) return;
  uploading.value = true;
  try {
    const dataUrl = await compressImage(file.file);
    setBackground(dataUrl);
    onFinish();
  } catch {
    onError();
  } finally {
    uploading.value = false;
  }
}
async function compressImage(file: File): Promise<string> {
  const source = await new Promise<string>((resolve, reject) => {
    const reader = new FileReader();
    reader.addEventListener('load', () => resolve(String(reader.result)), { once: true });
    reader.addEventListener('error', reject, { once: true });
    reader.readAsDataURL(file);
  });
  const image = await new Promise<HTMLImageElement>((resolve, reject) => {
    const element = new Image();
    element.addEventListener('load', () => resolve(element), { once: true });
    element.addEventListener('error', reject, { once: true });
    element.src = source;
  });
  const scale = Math.min(1, 1920 / image.naturalWidth);
  const canvas = document.createElement('canvas');
  canvas.width = Math.round(image.naturalWidth * scale);
  canvas.height = Math.round(image.naturalHeight * scale);
  canvas.getContext('2d')!.drawImage(image, 0, 0, canvas.width, canvas.height);
  return canvas.toDataURL('image/jpeg', 0.82);
}
</script>

<template>
  <div class="grid grid-cols-1 gap-12px xl:grid-cols-2">
    <NCard title="菜单排序" size="small" :bordered="false" class="card-wrapper">
      <template #header-extra>
        <div class="flex gap-8px"><NButton size="small" @click="reset">重置</NButton><NButton size="small" type="primary" @click="save">保存</NButton></div>
      </template>
      <VueDraggable v-model="order" :animation="160" class="flex-col gap-6px">
        <div v-for="key in order" :key="key" class="flex-y-center gap-10px rounded-6px bg-gray-50 px-12px py-9px cursor-grab dark:bg-white/5">
          <SvgIcon icon="mdi:drag" class="opacity-45" />
          <span class="text-sm">{{ labels[key] || key }}</span>
          <span class="ml-auto font-mono text-xs opacity-35">{{ key }}</span>
        </div>
      </VueDraggable>
    </NCard>

    <NCard title="页面背景" size="small" :bordered="false" class="card-wrapper">
      <div class="flex-col gap-12px">
        <NImage v-if="background" :src="background" height="220" object-fit="cover" class="rounded-8px" />
        <div class="flex gap-8px">
          <NUpload :show-file-list="false" accept="image/*" :custom-request="uploadBackground">
            <NButton size="small" type="primary" :loading="uploading">上传背景</NButton>
          </NUpload>
          <NButton v-if="background" size="small" @click="setBackground('')">清除背景</NButton>
        </div>
      </div>
    </NCard>
  </div>
</template>
