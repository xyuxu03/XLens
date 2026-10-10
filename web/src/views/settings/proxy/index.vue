<script setup lang="ts">
import { h, onMounted, ref } from 'vue';
import { useRoute } from 'vue-router';
import {
  NButton,
  NForm,
  NFormItem,
  NInput,
  NModal,
  NPopconfirm,
  NRadioButton,
  NRadioGroup,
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
  fetchSetDefaultProxy
} from '@/service/api';
import { formatFromNow } from '@/utils/format';
import { useTablePage } from '@/composables/useTablePage';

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

onMounted(load);

const { page, pageSize, paged, total, pageSizes } = useTablePage(() => proxies.value);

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
// proxy pool table
// ---------------------------------------------------------------------------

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
  <div class="flex-col h-full gap-12px">
    <!-- 标题栏：标题 + 默认代理提示 + 操作（XShell 三段式） -->
    <div class="flex-y-center gap-12px shrink-0 flex-wrap">
      <span class="flex-y-center gap-8px text-16px font-600 shrink-0">
        <SvgIcon :icon="route.meta.icon" :local-icon="route.meta.localIcon" class="text-20px" />
        代理池
      </span>
      <NTooltip trigger="hover" placement="bottom-start" style="max-width: 380px">
        <template #trigger>
          <SvgIcon icon="mdi:help-circle-outline" class="cursor-pointer text-base opacity-50 transition-opacity hover:opacity-90" />
        </template>
        支持 http://、https://、socks5://。项目在「新建项目 / 项目详情」里选择代理（不选 = 平台默认，直连 =
        显式直连）；naabu 仅支持 socks5，dnsx/tlsx 不走代理。
        <br />
        正在运行的扫描不受影响（其策略快照已固化），新扫描立即生效。
      </NTooltip>
      <template v-if="defaultProxy.id">
        <span class="text-sm opacity-70">
          当前默认：<span class="font-mono">{{ defaultProxy.url }}</span>
        </span>
        <NButton size="tiny" quaternary type="warning" :loading="settingDefault" @click="setDefault('')">
          清除默认
        </NButton>
      </template>
      <div class="flex-1" />
      <NSpace :size="12" class="shrink-0" :wrap="false">
        <NButton size="small" @click="load">
          <template #icon><SvgIcon icon="mdi:refresh" /></template>
          刷新
        </NButton>
        <NButton size="small" type="primary" @click="openCreate">
          <template #icon><SvgIcon icon="mdi:plus" /></template>
          新增代理
        </NButton>
      </NSpace>
    </div>

    <div class="card-wrapper flex-1 min-h-0 overflow-hidden bg-container">
      <NDataTable
        :columns="columns"
        :data="paged"
        :loading="loading"
        :bordered="false"
        size="small"
        :single-line="false"
        :scroll-x="1374"
        flex-height
        class="h-full"
      >
        <template #empty>
          <NEmpty description="暂无代理，点击右上角「新增代理」" size="large" class="py-12" />
        </template>
      </NDataTable>
    </div>

    <div class="flex-y-center gap-8px shrink-0">
      <div class="flex-1" />
      <NPagination v-model:page="page" v-model:page-size="pageSize" :item-count="total" :page-sizes="pageSizes" show-size-picker>
        <template #prefix>共 {{ total }} 条</template>
      </NPagination>
    </div>

    <!--
 create / edit modal (must stay inside the single root: a multi-root
         component breaks <Transition mode="out-in"> and blanks the router-view) 
-->
    <NModal v-model:show="showForm" preset="card" :title="editingId ? '编辑代理' : '新增代理'" style="width: 480px" :bordered="false">
      <NForm label-placement="top" :show-feedback="false">
        <NFormItem label="名称">
          <NInput v-model:value="form.name" placeholder="如 clash / corp-egress"  size="small" />
        </NFormItem>
        <NFormItem label="地址">
          <NInput v-model:value="form.url" placeholder="http://127.0.0.1:7890 或 socks5://127.0.0.1:1080"  size="small" />
        </NFormItem>
        <NFormItem label="备注">
          <NInput v-model:value="form.note" placeholder="用途说明（可选）"  size="small" />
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
  </div>
</template>

<style scoped></style>
