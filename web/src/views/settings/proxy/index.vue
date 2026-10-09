<script setup lang="ts">
import { h, onMounted, ref } from 'vue';
import { useRoute } from 'vue-router';
import {
  NAlert,
  NButton,
  NForm,
  NFormItem,
  NInput,
  NModal,
  NPopconfirm,
  NRadioButton,
  NRadioGroup,
  NSelect,
  NSpace,
  NSwitch,
  NTag,
  useMessage
} from 'naive-ui';
import {
  fetchListProxies,
  fetchCreateProxy,
  fetchUpdateProxy,
  fetchDeleteProxy,
  fetchGetDefaultProxy,
  fetchSetDefaultProxy,
  fetchGetCaptureConfig,
  fetchUpdateCaptureConfig,
  fetchDownloadCaptureCA,
  fetchListProjects
} from '@/service/api';
import { formatFromNow } from '@/utils/format';

const route = useRoute();
const message = useMessage();

const loading = ref(false);
const proxies = ref<Api.Proxy.ProxyItem[]>([]);
const defaultProxy = ref<Api.Proxy.DefaultProxy>({ id: '', name: '', url: '' });

async function load() {
  loading.value = true;
  const [listRes, defRes] = await Promise.all([fetchListProxies(), fetchGetDefaultProxy()]);
  if (!listRes.error && listRes.data) proxies.value = listRes.data.proxies ?? [];
  if (!defRes.error && defRes.data) defaultProxy.value = defRes.data;
  loading.value = false;
}

onMounted(() => {
  load();
  loadCapture();
});

// ---------------------------------------------------------------------------
// create / edit modal
// ---------------------------------------------------------------------------

const showForm = ref(false);
const saving = ref(false);
const editingId = ref<string | null>(null); // null = create
const form = ref<Api.Proxy.CreateProxy>({ name: '', url: '', note: '', enabled: true });

function openCreate() {
  editingId.value = null;
  form.value = { name: '', url: '', note: '', enabled: true };
  showForm.value = true;
}

function openEdit(row: Api.Proxy.ProxyItem) {
  editingId.value = row.id;
  form.value = { name: row.name, url: row.url, note: row.note ?? '', enabled: row.enabled };
  showForm.value = true;
}

function errText(err: unknown, fallback: string) {
  return (err as { response?: { data?: { error?: string } }; message?: string } | null)?.response?.data?.error
    || (err as { message?: string } | null)?.message
    || fallback;
}

async function submitForm() {
  const name = form.value.name.trim();
  const url = form.value.url.trim();
  if (!name) {
    message.warning('请输入代理名称');
    return;
  }
  if (!/^(http|https|socks5):\/\/.+/i.test(url)) {
    message.warning('代理地址需以 http://、https:// 或 socks5:// 开头');
    return;
  }
  saving.value = true;
  const payload = { name, url, note: form.value.note?.trim() ?? '', enabled: form.value.enabled ?? true };
  const { error } = editingId.value
    ? await fetchUpdateProxy(editingId.value, payload)
    : await fetchCreateProxy(payload);
  saving.value = false;
  if (error) {
    message.error(errText(error, '保存失败'));
    return;
  }
  showForm.value = false;
  message.success(editingId.value ? '代理已更新' : '代理已添加');
  load();
}

async function removeProxy(row: Api.Proxy.ProxyItem) {
  const { error } = await fetchDeleteProxy(row.id);
  if (error) {
    message.error(errText(error, '删除失败（可能仍被项目引用）'));
    return;
  }
  message.success(`已删除代理「${row.name}」`);
  load();
}

async function toggleProxy(row: Api.Proxy.ProxyItem, enabled: boolean) {
  const { error } = await fetchUpdateProxy(row.id, {
    name: row.name,
    url: row.url,
    note: row.note ?? '',
    enabled
  });
  if (error) {
    message.error(errText(error, '切换失败'));
    return;
  }
  row.enabled = enabled;
  if (!enabled && defaultProxy.value.id === row.id) {
    message.warning('平台默认代理已停用：未显式选择代理的项目将直连出站');
    await load();
  }
}

// ---------------------------------------------------------------------------
// platform default
// ---------------------------------------------------------------------------

const settingDefault = ref(false);

async function setDefault(id: string) {
  if (settingDefault.value) return;
  if (defaultProxy.value.id === id) return;
  const row = proxies.value.find(p => p.id === id);
  if (row && !row.enabled) {
    message.warning('已停用的代理不能设为默认');
    return;
  }
  settingDefault.value = true;
  const { data, error } = await fetchSetDefaultProxy(id);
  settingDefault.value = false;
  if (error) {
    message.error(errText(error, '设置失败'));
    return;
  }
  defaultProxy.value = data ?? { id: '', name: '', url: '' };
  message.success(id ? `已将「${row?.name ?? id}」设为平台默认代理` : '已清除平台默认代理（未选择代理的项目直连）');
}

// ---------------------------------------------------------------------------
// traffic capture proxy
// ---------------------------------------------------------------------------

const capture = ref<Api.Proxy.CaptureConfig | null>(null);
const captureForm = ref<Api.Proxy.SetCaptureConfig>({ enabled: false, listen: '127.0.0.1:8888', project: '' });
const captureSaving = ref(false);
const projectOptions = ref<{ label: string; value: string }[]>([]);

async function loadCapture() {
  const [capRes, projRes] = await Promise.all([fetchGetCaptureConfig(), fetchListProjects()]);
  if (!capRes.error && capRes.data) {
    capture.value = capRes.data;
    captureForm.value = { enabled: capRes.data.enabled, listen: capRes.data.listen, project: capRes.data.project };
  }
  if (!projRes.error && projRes.data) {
    projectOptions.value = projRes.data.map(p => ({ label: `${p.seq} · ${p.name}`, value: String(p.seq) }));
  }
}

async function saveCapture() {
  if (captureForm.value.enabled && !captureForm.value.project) {
    message.warning('启用流量捕获需选择归因项目');
    return;
  }
  captureSaving.value = true;
  const { data, error } = await fetchUpdateCaptureConfig({
    enabled: captureForm.value.enabled,
    listen: captureForm.value.listen.trim(),
    project: captureForm.value.project
  });
  captureSaving.value = false;
  if (error) {
    message.error(errText(error, '保存失败'));
    if (data) capture.value = data;
    return;
  }
  if (data) {
    capture.value = data;
    if (data.last_error) message.error(`配置已保存，但监听启动失败：${data.last_error}`);
    else message.success(data.enabled ? '流量捕获已启用' : '流量捕获已停用');
  }
}

async function downloadCA() {
  const { data, error } = await fetchDownloadCaptureCA();
  if (error || !data) {
    message.error('下载失败（流量捕获需处于运行状态）');
    return;
  }
  const url = URL.createObjectURL(data);
  const a = document.createElement('a');
  a.href = url;
  a.download = 'xlens-capture-ca.pem';
  a.click();
  URL.revokeObjectURL(url);
}

const schemeTagType = (scheme: string) => {
  if (scheme === 'socks5') return 'success' as const;
  if (scheme === 'https') return 'info' as const;
  return 'default' as const;
};

const columns = [
  {
    title: '默认',
    key: 'default',
    width: 84,
    render: (row: Api.Proxy.ProxyItem) =>
      h(
        NRadioGroup,
        {
          value: defaultProxy.value.id,
          onUpdateValue: (v: string) => {
            setDefault(v);
          }
        },
        { default: () => h(NRadioButton, { value: row.id, label: '默认', size: 'small' }) }
      )
  },
  {
    title: '名称',
    key: 'name',
    minWidth: 140,
    render: (row: Api.Proxy.ProxyItem) =>
      h('span', { class: 'font-medium' }, [
        row.name,
        row.id === defaultProxy.value.id
          ? h(NTag, { size: 'tiny', type: 'success', bordered: false, class: 'ml-2' }, { default: () => '默认' })
          : null
      ])
  },
  {
    title: '地址',
    key: 'url',
    minWidth: 220,
    render: (row: Api.Proxy.ProxyItem) => h('span', { class: 'font-mono text-xs' }, row.url)
  },
  {
    title: '协议',
    key: 'scheme',
    width: 90,
    render: (row: Api.Proxy.ProxyItem) =>
      h(NTag, { size: 'small', bordered: false, type: schemeTagType(row.scheme) }, { default: () => row.scheme })
  },
  {
    title: '启用',
    key: 'enabled',
    width: 80,
    render: (row: Api.Proxy.ProxyItem) =>
      h(NSwitch, {
        size: 'small',
        value: row.enabled,
        onUpdateValue: (v: boolean) => {
          toggleProxy(row, v);
        }
      })
  },
  { title: '备注', key: 'note', minWidth: 140, render: (row: Api.Proxy.ProxyItem) => row.note || '—' },
  {
    title: '创建',
    key: 'created_at',
    width: 130,
    render: (row: Api.Proxy.ProxyItem) => formatFromNow(row.created_at)
  },
  {
    title: '操作',
    key: 'actions',
    width: 130,
    render: (row: Api.Proxy.ProxyItem) =>
      h(NSpace, { size: 4 }, {
        default: () => [
          h(NButton, { size: 'tiny', quaternary: true, onClick: () => openEdit(row) }, { default: () => '编辑' }),
          h(
            NPopconfirm,
            { onPositiveClick: () => removeProxy(row) },
            {
              trigger: () => h(NButton, { size: 'tiny', type: 'error', quaternary: true }, { default: () => '删除' }),
              default: () => h('span', {}, `删除代理「${row.name}」？仍被项目引用时会删除失败。`)
            }
          )
        ]
      })
  }
];
</script>

<template>
  <div class="h-full overflow-y-auto p-4">
    <NSpace vertical :size="16">
      <!-- 代理池 -->
      <NCard :bordered="false" class="card-wrapper">
        <template #header>
          <div class="flex items-center gap-2">
            <SvgIcon :icon="route.meta.icon" :local-icon="route.meta.localIcon" class="text-xl" />
            <span class="text-base font-medium">代理池</span>
            <NTooltip trigger="hover" placement="bottom-start" style="max-width: 380px">
              <template #trigger>
                <SvgIcon icon="mdi:help-circle-outline" class="cursor-pointer text-base opacity-50 transition-opacity hover:opacity-90" />
              </template>
              支持 http://、https://、socks5://。项目在「新建项目 / 项目详情」里选择代理（不选 = 平台默认，直连 =
              显式直连）；naabu 仅支持 socks5，dnsx/tlsx 不走代理。
              <br />
              正在运行的扫描不受影响（其策略快照已固化），新扫描立即生效。
            </NTooltip>
          </div>
        </template>
        <template #header-extra>
          <NSpace :size="12">
            <NButton size="small" @click="load">
              <template #icon><SvgIcon icon="mdi:refresh" /></template>
              刷新
            </NButton>
            <NButton size="small" type="primary" @click="openCreate">
              <template #icon><SvgIcon icon="mdi:plus" /></template>
              新增代理
            </NButton>
          </NSpace>
        </template>
        <div class="mb-3 flex items-center gap-2 text-sm opacity-70">
          <span>
            当前默认：
            <span class="font-mono">{{ defaultProxy.url || '未设置（直连）' }}</span>
          </span>
          <NButton v-if="defaultProxy.id" size="tiny" quaternary type="warning" :loading="settingDefault" @click="setDefault('')">
            清除默认
          </NButton>
          <span class="text-xs opacity-60">
            未显式选择代理的项目使用默认代理；默认未设/停用时直连
          </span>
        </div>
        <NDataTable
          :columns="columns"
          :data="proxies"
          :loading="loading"
          :bordered="false"
          size="small"
          :single-line="false"
          :scroll-x="1374"
          :min-height="240"
        >
          <template #empty>
            <NEmpty description="暂无代理，点击右上角「新增代理」" size="large" class="py-12" />
          </template>
        </NDataTable>
      </NCard>

      <!-- 流量捕获代理 -->
      <NCard :bordered="false" class="card-wrapper">
        <template #header>
          <div class="flex items-center gap-2">
            <span>流量捕获代理</span>
            <NTag size="small" :bordered="false" :type="capture?.running ? 'success' : 'default'">
              {{ capture?.running ? '运行中' : capture?.enabled ? '未运行' : '已停用' }}
            </NTag>
          </div>
        </template>
        <template #header-extra>
          <span class="text-xs opacity-60">内嵌 MITM 代理：流经它的真实流量自动落入归因项目端点表</span>
        </template>
        <div class="grid grid-cols-1 gap-4 md:grid-cols-3">
          <NFormItem label="启用">
            <NSwitch v-model:value="captureForm.enabled" />
          </NFormItem>
          <NFormItem label="监听地址">
            <NInput v-model:value="captureForm.listen" placeholder="127.0.0.1:8888" />
          </NFormItem>
          <NFormItem label="归因项目">
            <NSelect
              v-model:value="captureForm.project"
              :options="projectOptions"
              placeholder="选择捕获流量归属的项目"
              filterable
            />
          </NFormItem>
        </div>
        <div class="flex items-center justify-between">
          <div class="text-xs opacity-60">
            浏览器/系统代理指向该地址后，真实浏览流量进入端点表；HTTPS 解密需
            <a class="cursor-pointer text-primary" @click="downloadCA">下载根证书</a>
            并加入信任库。
          </div>
          <NButton type="primary" size="small" :loading="captureSaving" @click="saveCapture">保存并应用</NButton>
        </div>
        <NAlert v-if="capture?.last_error" :bordered="false" type="error" class="mt-3 !text-xs">
          {{ capture.last_error }}
        </NAlert>
        <div v-if="capture?.running" class="mt-3 flex gap-4 text-xs opacity-70">
          <span>已捕获 {{ capture.captured }} 条</span>
          <span>范围外丢弃 {{ capture.dropped }} 条</span>
        </div>
      </NCard>
    </NSpace>
  </div>

  <!-- create / edit modal -->
  <NModal v-model:show="showForm" preset="card" :title="editingId ? '编辑代理' : '新增代理'" style="width: 480px" :bordered="false">
    <NForm label-placement="left" label-width="72">
      <NFormItem label="名称">
        <NInput v-model:value="form.name" placeholder="如 clash / corp-egress" />
      </NFormItem>
      <NFormItem label="地址">
        <NInput v-model:value="form.url" placeholder="http://127.0.0.1:7890 或 socks5://127.0.0.1:1080" />
      </NFormItem>
      <NFormItem label="备注">
        <NInput v-model:value="form.note" placeholder="用途说明（可选）" />
      </NFormItem>
      <NFormItem label="启用">
        <NSwitch v-model:value="form.enabled" />
      </NFormItem>
      <div class="flex justify-end gap-2">
        <NButton @click="showForm = false">取消</NButton>
        <NButton type="primary" :loading="saving" @click="submitForm">保存</NButton>
      </div>
    </NForm>
  </NModal>
</template>

<style scoped></style>
