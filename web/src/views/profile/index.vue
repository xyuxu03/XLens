<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue';
import { useRoute } from 'vue-router';
import { fetchGetProfile } from '@/service/api';

const route = useRoute();
const loading = ref(false);
const profile = ref<Api.Meta.Profile | null>(null);

const kind = computed(() => (route.query.kind as Api.Meta.ProfileKind) || 'domain');
const subject = computed(() => (route.query.subject as string) || '');
const projectId = computed(() => (route.query.project_id as string) || undefined);

async function load() {
  if (!subject.value) return;
  loading.value = true;
  const { data, error } = await fetchGetProfile(kind.value, subject.value, projectId.value);
  if (!error && data) profile.value = data;
  loading.value = false;
}

onMounted(load);
watch([kind, subject, projectId], load);

/** profile section order + labels */
const sections: { key: keyof Api.Meta.Profile; label: string }[] = [
  { key: 'subdomains', label: '子域名 / 域名' },
  { key: 'ips', label: 'IP' },
  { key: 'ports', label: '端口' },
  { key: 'services', label: '服务' },
  { key: 'urls', label: 'URL' },
  { key: 'webapps', label: 'Web 应用' },
  { key: 'technologies', label: '技术' },
  { key: 'certificates', label: '证书' },
  { key: 'asns', label: 'ASN' },
  { key: 'cdns', label: 'CDN' },
  { key: 'vulnerabilities', label: '漏洞' }
];

const presentSections = computed(() =>
  sections
    .map(s => ({ ...s, items: (profile.value?.[s.key] as Api.Asset.Asset[] | undefined) ?? [] }))
    .filter(s => s.items.length > 0)
);

function assetSubtitle(asset: Api.Asset.Asset): string {
  if (!asset.attrs) return '';
  const parts = Object.entries(asset.attrs)
    .slice(0, 3)
    .map(([k, v]) => `${k}: ${String(v)}`);
  return parts.join(' · ');
}
</script>

<template>
  <div class="h-full">
    <NSpace vertical :size="16">
      <NCard :bordered="false" class="card-wrapper">
        <div class="flex items-center gap-3">
          <SvgIcon icon="mdi:account-details" class="text-2xl text-primary" />
          <div>
            <div class="text-lg font-medium">
              <span class="font-mono">{{ subject || '—' }}</span>
            </div>
            <div class="text-xs opacity-60">资产画像 · {{ kind }}</div>
          </div>
        </div>
      </NCard>

      <div v-if="loading" class="py-12 text-center opacity-60">加载中…</div>

      <template v-else>
        <NGrid :x-gap="16" :y-gap="16" responsive="screen" item-responsive cols="1 s:2 m:3">
          <NGi v-for="section in presentSections" :key="section.key">
            <NCard :title="section.label" :bordered="false" class="card-wrapper" size="small">
              <template #header-extra>
                <span class="font-mono text-xs opacity-60 tabular-nums">{{ section.items.length }}</span>
              </template>
              <div class="flex max-h-64 flex-col gap-1.5 overflow-auto">
                <div v-for="a in section.items" :key="a.id">
                  <div class="font-mono text-sm" :class="section.key === 'vulnerabilities' ? 'text-red-600' : ''">{{ a.value }}</div>
                  <div v-if="assetSubtitle(a)" class="text-xs opacity-60">{{ assetSubtitle(a) }}</div>
                </div>
              </div>
            </NCard>
          </NGi>
        </NGrid>

        <NEmpty v-if="!presentSections.length" description="暂无画像数据" />
      </template>
    </NSpace>
  </div>
</template>

<style scoped></style>
