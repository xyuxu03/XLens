<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue';
import { useRoute } from 'vue-router';
import { fetchGetProfile } from '@/service/api';
import PageHero, { type HeroStat } from '@/components/custom/layout/page-hero.vue';
import SectionCard from '@/components/custom/ui/section-card.vue';
import EmptyState from '@/components/custom/ui/empty-state.vue';

const route = useRoute();
const loading = ref(false);
const profile = ref<Api.Meta.Profile | null>(null);

const kind = computed(() => (route.query.kind as Api.Meta.ProfileKind) || 'domain');
const subject = computed(() => (route.query.subject as string) || '');
const projectId = computed(() => (route.query.project_id as string) || undefined);

const KIND_LABELS: Record<Api.Meta.ProfileKind, string> = {
  domain: '域名',
  ip: 'IP',
  cidr: 'C 段',
  webapp: 'Web 应用',
  service: '服务'
};

async function load() {
  if (!subject.value) {
    profile.value = null;
    return;
  }
  loading.value = true;
  // Capture the request key so a slow response does not overwrite the
  // profile of a newer subject/kind query (A/B race).
  const requestedKey = `${kind.value}|${subject.value}|${projectId.value ?? ''}`;
  const { data, error } = await fetchGetProfile(kind.value, subject.value, projectId.value);
  const currentKey = `${kind.value}|${subject.value}|${projectId.value ?? ''}`;
  if (requestedKey !== currentKey) return; // stale response
  profile.value = !error && data ? data : null;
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

const totalItems = computed(() => presentSections.value.reduce((sum, section) => sum + section.items.length, 0));

const heroStats = computed<HeroStat[]>(() => [
  { icon: 'mdi:shape-outline', label: '资产类别', value: presentSections.value.length, tone: 'primary' },
  { icon: 'mdi:database-outline', label: '关联条目', value: totalItems.value.toLocaleString(), tone: 'info' },
  { icon: 'mdi:web', label: 'Web 应用', value: (profile.value?.webapps?.length ?? 0).toLocaleString(), tone: 'success' },
  { icon: 'mdi:shield-alert-outline', label: '漏洞', value: (profile.value?.vulnerabilities?.length ?? 0).toLocaleString(), tone: 'error' }
]);
</script>

<template>
  <div class="xl-page overflow-y-auto">
    <PageHero
      :title="subject || '资产画像'"
      description="按资产类别汇总该目标在整个攻击面上的关联信息"
      icon="mdi:account-box-outline"
      :stats="heroStats"
    >
      <template #actions>
        <NTag size="small" type="info" :bordered="false" round>{{ KIND_LABELS[kind] ?? kind }}</NTag>
      </template>
    </PageHero>

    <NSkeleton v-if="loading" :repeat="3" :sharp="false" class="h-120px rounded-8px" />

    <template v-else>
      <div v-if="presentSections.length" class="grid grid-cols-1 gap-12px md:grid-cols-2 xl:grid-cols-3">
        <SectionCard v-for="section in presentSections" :key="section.key" :title="section.label" :flush="true">
          <template #extra>
            <span class="profile-count xl-num">{{ section.items.length }}</span>
          </template>
          <div class="profile-list">
            <div v-for="a in section.items" :key="a.id" class="min-w-0">
              <div
                class="truncate font-mono text-sm"
                :class="section.key === 'vulnerabilities' ? 'text-error' : ''"
                :title="a.value"
              >
                {{ a.value }}
              </div>
              <div v-if="assetSubtitle(a)" class="truncate text-xs text-secondary" :title="assetSubtitle(a)">
                {{ assetSubtitle(a) }}
              </div>
            </div>
          </div>
        </SectionCard>
      </div>

      <div v-else class="xl-panel flex-center py-40px">
        <EmptyState
          icon="mdi:account-box-outline"
          title="暂无画像数据"
          description="该目标还没有被任何扫描任务采集到关联信息，完成一次扫描后再回来查看。"
        />
      </div>
    </template>
  </div>
</template>

<style scoped>
.profile-count {
  min-width: 22px;
  padding: 0 6px;
  color: var(--xl-text-secondary);
  font-size: 11px;
  line-height: 18px;
  text-align: center;
  background: var(--xl-inset);
  border: 1px solid var(--xl-border);
  border-radius: 9px;
}

.profile-list {
  display: flex;
  max-height: 256px;
  flex-direction: column;
  gap: 8px;
  overflow: auto;
  padding: 12px 16px;
}
</style>
