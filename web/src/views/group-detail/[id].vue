<script setup lang="ts">
import { computed, onMounted, reactive, ref } from 'vue';
import { useRoute, useRouter } from 'vue-router';
import { NTag } from 'naive-ui';
import AssetExplorer from '@/components/custom/asset/asset-explorer.vue';
import {
  fetchGetProject,
  fetchUpdateProjectAuth,
  fetchUpdateProjectEgress,
  fetchUpdateProjectScope,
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
const proxies = ref<Api.Proxy.ProxyItem[]>([]);
const defaultProxy = ref<Api.Proxy.DefaultProxy>({ id: '', name: '', url: '' });

const scopeDomains = computed(() => project.value?.scope_domains ?? []);
const scopeCidrs = computed(() => project.value?.scope_cidrs ?? []);
const scopeAll = computed(() => [...scopeDomains.value, ...scopeCidrs.value]);

const egressProxyLabel = computed(() => {
  const pid = project.value?.egress_policy?.proxy_id ?? '';
  if (pid === 'direct') return '直连扫描';
  if (!pid) return defaultProxy.value.url ? `经「${defaultProxy.value.name}」代理` : '默认直连';
  const p = proxies.value.find(x => x.id === pid);
  return p ? `经「${p.name}」代理` : '经代理扫描';
});

async function load() {
  loading.value = true;
  const [{ data, error }, listRes, defRes] = await Promise.all([fetchGetProject(projectId), fetchListProxies(), fetchGetDefaultProxy()]);
  if (!error && data) {
    project.value = data;
    syncAuthForm();
    syncEgressForm();
    scopeText.value = scopeAll.value.join('\n');
  }
  if (!listRes.error && listRes.data) proxies.value = listRes.data.proxies ?? [];
  if (!defRes.error && defRes.data) defaultProxy.value = defRes.data;
  loading.value = false;
}
onMounted(load);

async function copyRawId() {
  if (!project.value?.id) return;
  const ok = await copyToClipboard(project.value.id);
  if (ok) window.$message?.success('原始 ID 已复制');
}

// ---------------------------------------------------------------------------
// group settings drawer: scope / egress / auth
// ---------------------------------------------------------------------------
const settingsVisible = ref(false);
const scopeText = ref('');
const scopeSaving = ref(false);

const egressForm = ref({ proxyId: '', denyPrivate: true, denyMetadata: true });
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
  const opts = [];
  if (defaultProxy.value.url) opts.push({ label: `平台默认（${defaultProxy.value.name}）`, value: '' });
  opts.push({ label: '直连', value: 'direct' });
  for (const p of proxies.value.filter(x => x.enabled)) opts.push({ label: `${p.name} · ${p.url}`, value: p.id });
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
  if (data) project.value = data;
  window.$message?.success('出网策略已保存，新扫描生效');
}

async function saveScope() {
  scopeSaving.value = true;
  const domains: string[] = [];
  const cidrs: string[] = [];
  for (const raw of scopeText.value.split(/[\n,]/)) {
    const s = raw.trim();
    if (!s) continue;
    if (s.includes('/') || /^(\d{1,3}\.){3}\d{1,3}$/.test(s)) cidrs.push(s);
    else domains.push(s);
  }
  const { data, error } = await fetchUpdateProjectScope(projectId, { scope_domains: domains, scope_cidrs: cidrs });
  scopeSaving.value = false;
  if (error) return;
  if (data) project.value = data;
  window.$message?.success('资产范围已保存');
}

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
function textToHeaders(text: string): Record<string, string> {
  const out: Record<string, string> = {};
  for (const line of text.split('\n')) {
    const l = line.trim();
    if (!l) continue;
    const i = l.indexOf(':');
    if (i <= 0) continue;
    out[l.slice(0, i).trim()] = l.slice(i + 1).trim();
  }
  return out;
}
function syncAuthForm() {
  const a = (project.value?.config?.auth || {}) as Api.Project.Auth;
  authCookies.value = a.cookies || '';
  authHeadersText.value = headersToText(a.headers);
}
async function saveAuth() {
  authSaving.value = true;
  const auth: Api.Project.Auth = {};
  const headers = textToHeaders(authHeadersText.value);
  if (Object.keys(headers).length) auth.headers = headers;
  if (authCookies.value.trim()) auth.cookies = authCookies.value.trim();
  const { data, error } = await fetchUpdateProjectAuth(projectId, { auth: Object.keys(auth).length ? auth : null });
  authSaving.value = false;
  if (error) return;
  if (data) project.value = data;
  window.$message?.success(Object.keys(auth).length ? '认证配置已保存' : '已清除认证配置');
}
</script>

<template>
  <div class="flex-col h-full gap-12px">
    <div class="flex-y-center gap-12px shrink-0 flex-wrap">
      <NButton size="small" @click="router.push('/groups')">
        <template #icon><SvgIcon icon="mdi:arrow-left" /></template>
        返回
      </NButton>
      <span class="text-16px font-600">{{ project?.name || (loading ? '…' : '—') }}</span>
      <span v-if="project" class="font-mono text-xs opacity-60 cursor-pointer" title="复制原始 ID" @click="copyRawId">ID {{ project.seq }}</span>
      <NTag size="small" :bordered="false" type="info">{{ egressProxyLabel }}</NTag>
      <span v-if="project" class="text-xs opacity-50">创建于 {{ formatFromNow(project.created_at) }}</span>
      <div class="flex-1" />
      <NButton size="small" @click="settingsVisible = true">
        <template #icon><SvgIcon icon="mdi:cog-outline" /></template>
        组设置
      </NButton>
      <NButton size="small" @click="router.push({ path: '/tasks', query: { project_id: projectId } })">
        <template #icon><SvgIcon icon="mdi:history" /></template>
        扫描历史
      </NButton>
      <NButton size="small" type="primary" @click="router.push({ path: '/task-new', query: { project_id: projectId } })">
        <template #icon><SvgIcon icon="mdi:radar" /></template>
        新建扫描
      </NButton>
    </div>

    <div v-if="scopeAll.length" class="flex-y-center gap-6px shrink-0 flex-wrap">
      <span class="text-xs opacity-50">范围</span>
      <NTag v-for="s in scopeAll.slice(0, 4)" :key="s" size="small" :bordered="false">{{ s }}</NTag>
      <span v-if="scopeAll.length > 4" class="text-xs opacity-60" :title="scopeAll.join('\n')">+{{ scopeAll.length - 4 }}</span>
    </div>

    <div class="flex-1 min-h-0">
      <AssetExplorer scope="project" :project-id="projectId" sync-url />
    </div>

    <NDrawer v-model:show="settingsVisible" :width="560" placement="right">
      <NDrawerContent title="资产组设置" closable>
        <NTabs type="line" size="small">
          <NTabPane name="scope" tab="资产范围">
            <NForm label-placement="top" size="small" class="flex flex-col gap-12px">
              <NFormItem label="种子目标 / 范围（每行一个域名、IP 或 CIDR）">
                <NInput v-model:value="scopeText" type="textarea" :rows="10" placeholder="example.com&#10;1.2.3.0/24" />
              </NFormItem>
              <NButton type="primary" :loading="scopeSaving" @click="saveScope">保存范围</NButton>
            </NForm>
          </NTabPane>
          <NTabPane name="egress" tab="出网策略">
            <NForm label-placement="top" size="small" class="flex flex-col gap-12px">
              <NFormItem label="出站代理">
                <NSelect v-model:value="egressForm.proxyId" :options="proxyOptions()" />
              </NFormItem>
              <NFormItem label="禁内网地址（RFC1918 / 环回 / 链路本地）">
                <NSwitch v-model:value="egressForm.denyPrivate" />
              </NFormItem>
              <NFormItem label="禁云元数据（169.254.169.254 等）">
                <NSwitch v-model:value="egressForm.denyMetadata" />
              </NFormItem>
              <NButton type="primary" :loading="egressSaving" @click="saveEgress">保存出网策略</NButton>
            </NForm>
          </NTabPane>
          <NTabPane name="auth" tab="认证配置">
            <div class="flex flex-col gap-12px">
              <NTag size="small" :bordered="false" :type="hasAuth ? 'success' : 'default'" class="self-start">
                {{ hasAuth ? '已启用' : '未配置' }}
              </NTag>
              <div>
                <div class="mb-1 text-xs opacity-70">Cookie（原始 Cookie 头）</div>
                <NInput v-model:value="authCookies" type="textarea" :rows="3" placeholder="session=abc; token=xyz" />
              </div>
              <div>
                <div class="mb-1 text-xs opacity-70">请求头（每行一个 Key: Value）</div>
                <NInput v-model:value="authHeadersText" type="textarea" :rows="3" placeholder="Authorization: Bearer xxx" />
              </div>
              <NButton type="primary" :loading="authSaving" @click="saveAuth">保存认证配置</NButton>
            </div>
          </NTabPane>
        </NTabs>
      </NDrawerContent>
    </NDrawer>
  </div>
</template>
