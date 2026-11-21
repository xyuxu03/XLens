<script setup lang="ts">
import { computed, ref, watch } from 'vue';
import { useRouter } from 'vue-router';
import { fetchGetAssetGraph } from '@/service/api';
import { profileKindForAssetType } from '@/utils/format';

const show = defineModel<boolean>('show', { default: false });

const props = defineProps<{
  assetId?: string;
}>();

const router = useRouter();
const loading = ref(false);
const graph = ref<Api.Asset.AssetGraph | null>(null);

watch(
  () => [show.value, props.assetId] as const,
  ([visible, id]) => {
    if (!visible || !id) return;
    loading.value = true;
    // Capture the requested id so a slow response does not overwrite the
    // graph of a different asset after the drawer switches targets.
    const requestedId = id;
    void fetchGetAssetGraph(id).then(({ data, error }) => {
      if (props.assetId !== requestedId) return; // stale response
      graph.value = !error && data ? data : null;
      loading.value = false;
    });
  },
  { immediate: true }
);

/** peers keyed by relation with direction (the asset may be src or dst) */
const relationGroups = computed(() => {
  if (!graph.value) return [] as { relation: string; peers: Api.Asset.Asset[] }[];
  const byId = new Map<string, Api.Asset.Asset>();
  for (const p of graph.value.peers) byId.set(p.id, p);
  const groups = new Map<string, Api.Asset.Asset[]>();
  for (const e of graph.value.edges) {
    const other = e.src_id === graph.value.asset.id ? byId.get(e.dst_id) : byId.get(e.src_id);
    if (!other) continue;
    const list = groups.get(e.relation) || [];
    if (!list.includes(other)) list.push(other);
    groups.set(e.relation, list);
  }
  return [...groups.entries()].map(([relation, peers]) => ({ relation, peers })).sort((a, b) => b.peers.length - a.peers.length);
});

const relationLabels: Record<string, string> = {
  subdomain_of: '子域属于',
  cnames_to: 'CNAME 指向',
  resolves_to: '解析到',
  binds_on: '绑定于',
  listens_on: '监听于',
  served_by: '由…提供服务',
  belongs_to: '归属于',
  uses_tech: '使用技术',
  has_vuln: '存在漏洞',
  issued_for: '签发给',
  announced_by: '由…宣告',
  protected_by: '受…防护'
};

function goProfile(a: Api.Asset.Asset) {
  show.value = false;
  router.push({ path: '/profile', query: { kind: profileKindForAssetType(a.type), subject: a.value } });
}
</script>

<template>
  <NDrawer v-model:show="show" :width="420" placement="right">
    <NDrawerContent title="关联资产" closable>
      <NSpin :show="loading">
        <div v-if="graph" class="flex flex-col gap-4">
          <NCard size="small" :bordered="true">
            <div class="flex items-center gap-2">
              <NTag size="small" :bordered="false">{{ graph.asset.type }}</NTag>
              <span class="font-mono text-sm font-medium break-all">{{ graph.asset.value }}</span>
            </div>
          </NCard>

          <div v-if="relationGroups.length === 0" class="py-8">
            <NEmpty description="暂无关联资产" size="large" />
          </div>

          <div v-for="g in relationGroups" :key="g.relation" class="flex flex-col gap-1.5">
            <div class="flex items-center gap-2">
              <span class="text-xs font-medium text-secondary">{{ relationLabels[g.relation] || g.relation }}</span>
              <NTag size="tiny" :bordered="false" round>{{ g.peers.length }}</NTag>
            </div>
            <div class="flex flex-col gap-1">
              <div
                v-for="p in g.peers"
                :key="p.id"
                class="flex cursor-pointer items-center gap-2 rounded border border-[var(--xl-border)] px-2 py-1.5 transition hover:border-primary hover:bg-[var(--xl-inset)]"
                @click="goProfile(p)"
              >
                <NTag size="tiny" :bordered="false" class="shrink-0">{{ p.type }}</NTag>
                <span class="truncate font-mono text-xs">{{ p.value }}</span>
              </div>
            </div>
          </div>
        </div>
        <div v-else-if="!loading" class="py-8">
          <NEmpty description="未找到资产" size="large" />
        </div>
      </NSpin>
    </NDrawerContent>
  </NDrawer>
</template>
