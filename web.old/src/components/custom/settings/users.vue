<script setup lang="ts">
import { h, onMounted, ref } from 'vue';
import { useRoute } from 'vue-router';
import { NButton, NModal, NForm, NFormItem, NInput, NSelect, NTag, useMessage } from 'naive-ui';
import type { FormInst } from 'naive-ui';
import { fetchListUsers, fetchCreateUser, fetchPatchUser } from '@/service/api';
import { MODAL_WIDTH } from '@/constants/ui';
import { useTablePage } from '@/composables/useTablePage';
import { formatFromNow } from '@/utils/format';

const route = useRoute();
const message = useMessage();
const loading = ref(false);
const users = ref<Api.User.User[]>([]);

const roleOptions = [
  { label: '系统管理员', value: 'system_admin' },
  { label: '管理员', value: 'admin' },
  { label: '只读', value: 'viewer' }
];

function roleLabel(role: Api.User.Role) {
  return roleOptions.find(o => o.value === role)?.label ?? role;
}

async function load() {
  loading.value = true;
  const { data, error } = await fetchListUsers();
  if (!error && data) users.value = data;
  else {
    const status = (error as { response?: { status?: number } } | null)?.response?.status;
    if (status === 403) message.error('仅系统管理员可管理账号');
  }
  loading.value = false;
}

onMounted(load);

const { page, pageSize, paged, total, pageSizes } = useTablePage(() => users.value);

// ---------------------------------------------------------------------------
// create
// ---------------------------------------------------------------------------

const showCreate = ref(false);
const createRef = ref<FormInst | null>(null);
const createForm = ref({ username: '', password: '', role: 'viewer' as Api.User.Role });

async function submitCreate() {
  await createRef.value?.validate();
  const { error } = await fetchCreateUser({
    username: createForm.value.username,
    password: createForm.value.password,
    role: createForm.value.role
  });
  if (!error) {
    message.success('账号已创建');
    showCreate.value = false;
    createForm.value = { username: '', password: '', role: 'viewer' };
    load();
  }
}

// ---------------------------------------------------------------------------
// row actions: password / role / disable
// ---------------------------------------------------------------------------

const resetTarget = ref<Api.User.User | null>(null);
const resetPassword = ref('');
const resetting = ref(false);
function openResetPassword(row: Api.User.User) {
  resetTarget.value = row;
  resetPassword.value = '';
}
async function submitResetPassword() {
  if (resetPassword.value.length < 8) {
    message.warning('密码至少 8 位');
    return;
  }
  resetting.value = true;
  const { error } = await fetchPatchUser(resetTarget.value!.id, { password: resetPassword.value });
  resetting.value = false;
  if (error) return;
  message.success('密码已更新');
  resetTarget.value = null;
}

// system_admin accounts are protected server-side (no demote/disable);
// the UI mirrors that.
async function changeRole(row: Api.User.User, role: Api.User.Role) {
  if (role === row.role) return;
  const { error } = await fetchPatchUser(row.id, { role });
  if (!error) message.success(`角色已切换为 ${roleLabel(role)}`);
  load();
}

async function toggleDisabled(row: Api.User.User) {
  const { error } = await fetchPatchUser(row.id, { disabled: !row.disabled });
  if (!error) message.success(row.disabled ? '账号已启用' : '账号已禁用');
  load();
}

const columns = [
  { title: '用户名', key: 'username', width: 180, render: (row: Api.User.User) => h('span', { class: 'font-medium' }, row.username) },
  {
    title: '角色',
    key: 'role',
    width: 150,
    render: (row: Api.User.User) =>
      h(
        NTag,
        {
          size: 'small',
          bordered: false,
          type: row.role === 'system_admin' ? 'error' : row.role === 'admin' ? 'success' : 'default'
        },
        { default: () => roleLabel(row.role) }
      )
  },
  {
    title: '状态',
    key: 'disabled',
    width: 90,
    render: (row: Api.User.User) =>
      h(NTag, { size: 'small', bordered: false, type: row.disabled ? 'error' : 'info' }, { default: () => (row.disabled ? '已禁用' : '正常') })
  },
  { title: '最近登录', key: 'last_login_at', width: 150, render: (row: Api.User.User) => (row.last_login_at ? formatFromNow(row.last_login_at) : '—') },
  { title: '创建', key: 'created_at', width: 150, render: (row: Api.User.User) => formatFromNow(row.created_at) },
  {
    title: '操作',
    key: 'actions',
    width: 300,
    render: (row: Api.User.User) => {
      const actions = [
        h(NButton, { size: 'tiny', quaternary: true, onClick: () => openResetPassword(row) }, { default: () => '改密码' })
      ];
      if (row.role !== 'system_admin') {
        actions.push(
          h(NSelect, {
            size: 'tiny',
            value: row.role,
            options: roleOptions,
            class: 'w-120px',
            onUpdateValue: (v: Api.User.Role) => changeRole(row, v)
          }),
          h(
            NButton,
            { size: 'tiny', quaternary: true, type: row.disabled ? undefined : 'warning', onClick: () => toggleDisabled(row) },
            { default: () => (row.disabled ? '启用' : '禁用') }
          )
        );
      }
      return h('div', { class: 'flex items-center gap-2' }, actions);
    }
  }
];
</script>

<template>
  <div class="xl-tab-stack h-full min-h-0">
    <div class="xl-page-header">
      <span class="xl-page-title">
        <SvgIcon :icon="route.meta.icon" :local-icon="route.meta.localIcon" class="text-20px" />
        账号管理
      </span>
      <div class="flex-1" />
      <NButton type="primary" size="small" class="shrink-0" @click="showCreate = true">新建账号</NButton>
    </div>

    <div class="xl-data-region">
      <NDataTable
        :columns="columns"
        :data="paged"
        :loading="loading"
        :row-key="(row: Api.User.User) => row.id"
        :scroll-x="1020"
        flex-height
        class="h-full"
      />
    </div>

    <div class="xl-pagination">
      <div class="flex-1" />
      <NPagination v-model:page="page" v-model:page-size="pageSize" :item-count="total" :page-sizes="pageSizes" show-size-picker>
        <template #prefix>共 {{ total }} 条</template>
      </NPagination>
    </div>

    <NModal v-model:show="showCreate" preset="card" title="新建账号" :style="{ width: `${MODAL_WIDTH.form}px`, maxWidth: 'calc(100vw - 40px)' }">
      <NForm ref="createRef" :model="createForm" label-placement="top" :show-feedback="false">
        <NFormItem label="用户名" path="username" :rule="{ required: true, message: '请输入用户名' }">
          <NInput v-model:value="createForm.username" placeholder="用户名" />
        </NFormItem>
        <NFormItem label="密码" path="password" :rule="{ required: true, message: '请输入密码，至少 8 位' }">
          <NInput v-model:value="createForm.password" type="password" show-password-on="click" placeholder="至少 8 位" />
        </NFormItem>
        <NFormItem label="角色" path="role">
          <NSelect v-model:value="createForm.role" :options="roleOptions" />
        </NFormItem>
        <div class="flex justify-end gap-2">
          <NButton @click="showCreate = false">取消</NButton>
          <NButton type="primary" @click="submitCreate">创建</NButton>
        </div>
      </NForm>
    </NModal>

    <NModal :show="Boolean(resetTarget)" preset="card" :title="`重置密码 · ${resetTarget?.username ?? ''}`" :style="{ width: `${MODAL_WIDTH.form}px`, maxWidth: 'calc(100vw - 40px)' }" @update:show="resetTarget = null">
      <NForm label-placement="top" :show-feedback="false">
        <NFormItem label="新密码">
          <NInput v-model:value="resetPassword" type="password" show-password-on="click" placeholder="至少 8 位" @keyup.enter="submitResetPassword" />
        </NFormItem>
        <div class="flex justify-end gap-8px">
          <NButton @click="resetTarget = null">取消</NButton>
          <NButton type="primary" :loading="resetting" :disabled="resetPassword.length < 8" @click="submitResetPassword">确认</NButton>
        </div>
      </NForm>
    </NModal>
  </div>
</template>
