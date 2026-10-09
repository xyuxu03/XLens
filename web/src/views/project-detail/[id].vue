<script setup lang="ts">
import { computed, onMounted, ref } from 'vue';
import { useRoute, useRouter } from 'vue-router';
import AssetTypeList from '@/components/custom/asset-type-list/index.vue';
import {
  fetchGetProject,
  fetchUpdateProjectAuth,
  fetchUpdateProjectEgress,
  fetchListProxies,
  fetchGetDefaultProxy
} from '@/service/api';
import { formatFromNow } from '@/utils/format';
import { copyToClipboard } from '@/utils/clipboard';

const route = useRoute();
const router = useRouter();
const projectId = route.params.id as string;

const loading = ref(false);
const project = ref<Api.Project.Project | null>(null);

/** proxy pool + platform default (per-project selection source, 设置 → 代理) */
const proxies = ref<Api.Proxy.ProxyItem[]>([]);
const defaultProxy = ref<Api.Proxy.DefaultProxy>({ id: '', name: '', url: '' });

/** Copy the raw UUID id (API/script addressing) without occupying the visual field. */
async function copyRawId() {
  if (!project.value?.id) return;
  const ok = await copyToClipboard(project.value.id);
  if (ok) window.$message?.success('原始 ID 已复制');
  else window.$message?.error('复制失败，请手动选择复制');
}

async function load() {
  loading.value = true;
  const [{ data, error }, listRes, defRes] = await Promise.all([
    fetchGetProject(projectId),
    fetchListProxies(),
    fetchGetDefaultProxy()
  ]);
  if (!error && data) {
    project.value = data;
    syncAuthForm();
    syncEgressForm();
  }
  if (!listRes.error && listRes.data) proxies.value = listRes.data.proxies ?? [];
  if (!defRes.error && defRes.data) defaultProxy.value = defRes.data;
  loading.value = false;
}

onMounted(load);

// ---------------------------------------------------------------------------
// Auth material (project-level headers/cookies applied to web-facing scans)
// ---------------------------------------------------------------------------

const authCookies = ref('');
const authHeadersText = ref('');
const authSaving = ref(false);
const hasAuth = computed(() => Boolean(project.value?.config?.auth));

function headersToText(h?: Record<string, string>) {
  if (!h) return '';
  return Object.entries(h)
    .map(([k, v]) => `${k}: ${v}`)
    .join('\n');
}

/** parse "Key: Value" lines (one per header) into a map */
function textToHeaders(text: string): Record<string, string> {
  const out: Record<string, string> = {};
  for (const line of text.split('\n')) {
    const l = line.trim();
    if (!l) continue;
    const i = l.indexOf(':');
    if (i <= 0) continue;
    const k = l.slice(0, i).trim();
    const v = l.slice(i + 1).trim();
    if (k && v) out[k] = v;
  }
  return out;
}

function syncAuthForm() {
  const a = (project.value?.config?.auth || {}) as Api.Project.Auth;
  authCookies.value = a.cookies || '';
  authHeadersText.value = headersToText(a.headers);
}

// ---------------------------------------------------------------------------
// Egress policy (proxy selection + deny guards)
// ---------------------------------------------------------------------------

const egressForm = ref<{ proxyId: string; denyPrivate: boolean; denyMetadata: boolean }>({
  proxyId: '',
  denyPrivate: true,
  denyMetadata: true
});
const egressSaving = ref(false);

function syncEgressForm() {
  const e = project.value?.egress_policy || {};
  egressForm.value = {
    proxyId: (e.proxy_id as string) ?? '',
    denyPrivate: e.deny_private !== false,
    denyMetadata: e.deny_metadata !== false
  };
}

const proxyOptions = () => {
  const opts = [
    {
      label: defaultProxy.value.url ? `平台默认（${defaultProxy.value.name}）` : '平台默认（未设置，直连）',
      value: ''
    },
    { label: '直连（绕过平台默认）', value: 'direct' }
  ];
  for (const p of proxies.value.filter(x => x.enabled)) {
    opts.push({ label: `${p.name} · ${p.url}`, value: p.id });
  }
  return opts;
};

async function saveEgress() {
  egressSaving.value = true;
  const { data, error } = await fetchUpdateProjectEgress(projectId, {
    proxy_id: egressForm.value.proxyId,
    deny_private: egressForm.value.denyPrivate,
    deny_metadata: egressForm.value.denyMetadata
  });
  egressSaving.value = false;
  if (error) return;
  if (data) {
    project.value = data;
    syncEgressForm();
  }
  window.$message?.success('出网策略已保存，新扫描生效');
}

/** resolved proxy label for the header line */
const egressProxyLabel = computed(() => {
  const pid = project.value?.egress_policy?.proxy_id ?? '';
  if (pid === 'direct') return '直连扫描';
  if (!pid) return defaultProxy.value.url ? `经「${defaultProxy.value.name}」代理扫描` : '默认直连扫描';
  const p = proxies.value.find(x => x.id === pid);
  return p ? `经「${p.name}」代理扫描` : '经代理扫描';
});

async function saveAuth() {
  authSaving.value = true;
  const auth: Api.Project.Auth = {};
  const headers = textToHeaders(authHeadersText.value);
  if (Object.keys(headers).length) auth.headers = headers;
  if (authCookies.value.trim()) auth.cookies = authCookies.value.trim();
  const { data, error } = await fetchUpdateProjectAuth(projectId, {
    auth: Object.keys(auth).length ? auth : null
  });
  authSaving.value = false;
  if (error) return;
  if (data) {
    project.value = data;
    syncAuthForm();
  }
  window.$message?.success(Object.keys(auth).length ? '认证配置已保存' : '已清除认证配置');
}

/** recon-phase tabs → asset type groups (mirrors the scan detail mapping) */
const tabs: { name: string; label: string; types: Api.Asset.AssetType[] }[] = [
  { name: 'root', label: '根域名', types: ['domain'] },
  { name: 'subdomain', label: '子域名', types: ['subdomain'] },
  { name: 'dns', label: 'DNS', types: ['ip', 'cdn'] },
  { name: 'ip', label: 'IP', types: ['cidr'] },
  { name: 'port', label: '端口', types: ['port'] },
  { name: 'web', label: 'WEB', types: ['url', 'webapp', 'service'] },
  { name: 'api', label: 'API', types: ['endpoint'] },
  { name: 'vuln', label: '漏洞', types: ['vulnerability'] }
];
const activeTab = ref('root');
</script>

<template>
  <div class="h-full overflow-y-auto p-4">
    <NSpace vertical :size="16">
      <!-- header -->
      <NCard :bordered="false" class="card-wrapper">
        <div class="flex items-start justify-between">
          <div>
            <div class="flex items-center gap-3">
              <div class="text-lg font-medium">{{ project?.name || (loading ? '…' : '—') }}</div>
              <span v-if="project" class="font-mono text-sm font-medium">ID {{ project.seq }}</span>
              <NButton v-if="project" size="tiny" quaternary title="复制原始 ID" @click="copyRawId">
                <span class="text-xs opacity-60">⧉</span>
              </NButton>
            </div>
            <div class="mt-1 font-mono text-xs opacity-60">
              创建于 {{ formatFromNow(project?.created_at) }} ·
              {{ egressProxyLabel }}
            </div>
          </div>
          <NSpace :size="8">
            <NButton size="small" @click="router.push({ path: '/tasks/scans', query: { project_id: projectId } })">
              <template #icon><SvgIcon icon="mdi:history" /></template>
              扫描历史
            </NButton>
            <NButton size="small" type="primary" @click="router.push({ path: '/tasks/new', query: { project_id: projectId } })">
              <template #icon><SvgIcon icon="mdi:radar" /></template>
              新建扫描
            </NButton>
          </NSpace>
        </div>
      </NCard>

      <!-- egress policy: per-project proxy selection + deny guards -->
      <NCard :bordered="false" class="card-wrapper">
        <template #header>
          <div class="flex items-center gap-2">
            <span>出网策略</span>
            <NTag size="small" :bordered="false" :type="egressForm.proxyId === 'direct' ? 'default' : 'info'">
              {{ egressProxyLabel }}
            </NTag>
          </div>
        </template>
        <template #header-extra>
          <span class="text-xs opacity-60">保存后对新扫描生效；正在运行的扫描不受影响</span>
        </template>
        <div class="grid grid-cols-1 gap-4 md:grid-cols-3">
          <NFormItem label="出站代理">
            <NSelect v-model:value="egressForm.proxyId" :options="proxyOptions()" placeholder="扫描流量经哪个代理出站" />
          </NFormItem>
          <NFormItem label="禁内网地址">
            <NSwitch v-model:value="egressForm.denyPrivate" />
            <span class="ml-2 text-xs opacity-60">拒绝 RFC1918/环回/链路本地目标</span>
          </NFormItem>
          <NFormItem label="禁云元数据">
            <NSwitch v-model:value="egressForm.denyMetadata" />
            <span class="ml-2 text-xs opacity-60">拒绝 169.254.169.254 等</span>
          </NFormItem>
        </div>
        <div class="flex justify-end">
          <NButton size="small" type="primary" :loading="egressSaving" @click="saveEgress">保存出网策略</NButton>
        </div>
      </NCard>

      <!-- auth material: reach behind-login assets -->
      <NCard :bordered="false" class="card-wrapper">
        <template #header>
          <div class="flex items-center gap-2">
            <span>认证配置</span>
            <NTag size="small" :bordered="false" :type="hasAuth ? 'success' : 'default'">
              {{ hasAuth ? '已启用' : '未配置' }}
            </NTag>
          </div>
        </template>
        <template #header-extra>
          <span class="text-xs opacity-60">作用于 http_probe / crawl / vuln_scan，让登录态资产可被扫到</span>
        </template>
        <div class="grid grid-cols-1 gap-4 md:grid-cols-2">
          <div>
            <div class="mb-1 text-xs opacity-70">Cookie（原始 Cookie 头）</div>
            <NInput v-model:value="authCookies" type="textarea" :rows="3" placeholder="session=abc; token=xyz" />
          </div>
          <div>
            <div class="mb-1 text-xs opacity-70">请求头（每行一个 Key: Value）</div>
            <NInput v-model:value="authHeadersText" type="textarea" :rows="3" placeholder="Authorization: Bearer xxx" />
          </div>
        </div>
        <div class="mt-3 flex justify-end">
          <NButton size="small" type="primary" :loading="authSaving" @click="saveAuth">保存认证配置</NButton>
        </div>
      </NCard>

      <!-- asset tabs: select a tab → the project's scanned assets of that kind -->
      <NCard :bordered="false" class="card-wrapper">
        <NTabs v-model:value="activeTab" type="line" size="small" animated>
          <NTabPane v-for="t in tabs" :key="t.name" :name="t.name" :tab="t.label">
            <div class="pt-2">
              <AssetTypeList :types="t.types" :project-id="projectId" />
            </div>
          </NTabPane>
        </NTabs>
      </NCard>
    </NSpace>
  </div>
</template>

<style scoped></style>
