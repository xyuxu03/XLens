<script setup lang="ts">
import { computed, defineAsyncComponent, ref } from 'vue';
import { useRoute, useRouter } from 'vue-router';

/** 系统设置：单一入口 + Tab 化（ARL-Next IA），支持 ?tab= 深链 */
const tabs = [
  { key: 'proxy', label: '代理池', icon: 'mdi:swap-horizontal', component: defineAsyncComponent(() => import('@/components/custom/settings/proxy.vue')) },
  {
    key: 'notifications',
    label: '通知渠道',
    icon: 'mdi:bell-outline',
    component: defineAsyncComponent(() => import('@/components/custom/settings/notifications.vue'))
  },
  { key: 'runtime', label: '扫描与安全', icon: 'mdi:speedometer', component: defineAsyncComponent(() => import('@/components/custom/settings/runtime-settings.vue')) },
  { key: 'cdn', label: 'CDN 规则', icon: 'mdi:cloud-outline', component: defineAsyncComponent(() => import('@/components/custom/settings/cdn-rules.vue')) },
  { key: 'backup', label: '备份恢复', icon: 'mdi:database-outline', component: defineAsyncComponent(() => import('@/components/custom/settings/backup-restore.vue')) },
  { key: 'update', label: '版本与更新', icon: 'mdi:update', component: defineAsyncComponent(() => import('@/components/custom/settings/system-update.vue')) },
  { key: 'interface', label: '菜单与界面', icon: 'mdi:view-dashboard-outline', component: defineAsyncComponent(() => import('@/components/custom/settings/interface-settings.vue')) },
  { key: 'users', label: '账号与权限', icon: 'mdi:account-multiple-outline', component: defineAsyncComponent(() => import('@/components/custom/settings/users.vue')) },
  { key: 'audit', label: '审计日志', icon: 'mdi:shield-account-outline', component: defineAsyncComponent(() => import('@/components/custom/settings/audit.vue')) }
];

const route = useRoute();
const router = useRouter();
const active = ref((route.query.tab as string) || 'proxy');
const current = computed(() => tabs.find(t => t.key === active.value) ?? tabs[0]!);
const settingsSearch = ref('');
const searchOptions = computed(() => tabs.map(tab => ({ label: tab.label, value: tab.key })));

function onTabChange(key: string) {
  active.value = key;
  settingsSearch.value = '';
  router.replace({ query: { ...route.query, tab: key } });
}
</script>

<template>
  <div class="h-full">
    <NCard size="small" :bordered="false" class="xl-workbench" content-class="h-full flex flex-col">
    <div class="xl-toolbar">
      <span class="xl-page-title">
        <SvgIcon icon="mdi:cog-outline" class="text-20px" />
        系统设置
      </span>
      <NAutoComplete
        v-model:value="settingsSearch"
        :options="searchOptions"
        size="small"
        placeholder="搜索设置"
        clearable
        style="width: 220px"
        @select="onTabChange"
      />
    </div>
    <NTabs :value="active" type="card" size="small" class="xl-tabs" @update:value="onTabChange">
      <NTab v-for="t in tabs" :key="t.key" :name="t.key">
        <span class="flex-y-center gap-4px"><SvgIcon :icon="t.icon" />{{ t.label }}</span>
      </NTab>
    </NTabs>
    <div class="flex-1 min-h-0 overflow-y-auto">
      <KeepAlive><component :is="current.component" /></KeepAlive>
    </div>
    </NCard>
  </div>
</template>
