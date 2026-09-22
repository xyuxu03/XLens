<script setup lang="ts">
import { computed, ref } from 'vue';
import type { MenuOption } from 'naive-ui';
import { localStg } from '@/utils/storage';

const token = computed(() => localStg.get('token') || '');

async function copyText(text: string, what: string) {
  try {
    await navigator.clipboard.writeText(text);
    window.$message?.success(`${what}已复制`);
  } catch {
    window.$message?.error('复制失败，请手动复制');
  }
}

const origin = computed(() => window.location.origin.replace(/\/$/, ''));

/** MCP tool inventory (architecture §11) */
const toolGroups: { label: string; tools: string[] }[] = [
  { label: '项目', tools: ['create_project', 'list_projects', 'get_project'] },
  {
    label: '扫描',
    tools: ['create_scan', 'estimate_scan', 'get_scan', 'list_scans', 'cancel_scan', 'pause_scan', 'resume_scan', 'retry_scan', 'append_stage', 'get_scan_results', 'get_scan_events']
  },
  { label: '便捷扫描', tools: ['scan_domain', 'scan_subdomain', 'scan_ip', 'scan_cidr', 'scan_ip_range', 'scan_asn', 'scan_url', 'scan_batch'] },
  { label: '单能力', tools: ['run_dns', 'scan_ports', 'probe_http', 'inspect_tls', 'crawl_web', 'run_nuclei'] },
  { label: '查询', tools: ['list_assets', 'search_assets', 'get_asset', 'get_asset_graph', 'list_urls', 'list_endpoints', 'get_endpoint', 'list_apis', 'get_webapp_apis'] },
  { label: '画像', tools: ['get_domain_profile', 'get_ip_profile', 'get_cidr_profile', 'get_webapp_profile', 'get_service_profile'] },
  { label: '元信息', tools: ['list_capabilities', 'list_pipelines', 'list_policies'] },
  { label: 'OOB', tools: ['oob_new_session', 'oob_get_interactions'] }
];

/** opencode / claude-style client config snippet */
const httpSnippet = computed(
  () => `{
  "mcpServers": {
    "xlens": {
      "url": "${origin.value}/mcp",
      "headers": { "Authorization": "Bearer ${token.value || '<token>'}" }
    }
  }
}`
);

const stdioSnippet = `{
  "mcpServers": {
    "xlens": {
      "command": "xlens",
      "args": ["mcp"]
    }
  }
}`;

type Section = 'status' | 'token' | 'config' | 'tools';
const section = ref<Section>('status');

const sectionTitle: Record<Section, string> = {
  status: '服务状态',
  token: '访问令牌',
  config: '客户端配置',
  tools: '工具清单'
};

const menuOptions: MenuOption[] = (['status', 'token', 'config', 'tools'] as Section[]).map(k => ({
  label: sectionTitle[k],
  key: k
}));

const totalTools = computed(() => toolGroups.reduce((n, g) => n + g.tools.length, 0));
</script>

<template>
  <div class="flex h-full items-stretch gap-4 overflow-hidden p-4">
    <!-- 左侧分节导航 -->
    <NCard :bordered="false" class="card-wrapper w-220px shrink-0" content-style="padding: 12px 8px;">
      <NMenu v-model:value="section" :options="menuOptions" :indent="16" />
    </NCard>

    <!-- 右侧内容区 -->
    <div class="min-w-0 flex-1 overflow-y-auto">
      <!-- 服务状态 -->
      <NCard v-if="section === 'status'" :bordered="false" class="card-wrapper">
        <template #header>
          <div class="flex items-center gap-2">
            <span class="text-base font-medium">MCP 服务</span>
            <NTag size="small" type="success" :bordered="false">已启用</NTag>
          </div>
        </template>
        <div class="grid grid-cols-1 gap-4 md:grid-cols-2">
          <div class="rounded-lg border border-gray-100 p-4">
            <div class="mb-1 text-sm font-medium">Streamable HTTP</div>
            <div class="text-xs text-gray-400">与 REST 同端口、同 Bearer 鉴权（支持控制台登录态 JWT）</div>
            <div class="mt-2 rounded bg-gray-50 p-2 font-mono text-xs">{{ origin }}/mcp</div>
          </div>
          <div class="rounded-lg border border-gray-100 p-4">
            <div class="mb-1 text-sm font-medium">Stdio（本地，免鉴权）</div>
            <div class="text-xs text-gray-400">子命令运行</div>
            <div class="mt-2 rounded bg-gray-50 p-2 font-mono text-xs">xlens mcp</div>
          </div>
          <div class="rounded-lg border border-gray-100 p-4">
            <div class="mb-1 text-sm font-medium">工具总数</div>
            <div class="mt-2 font-mono text-2xl tabular-nums">{{ totalTools }}</div>
            <div class="mt-1 text-xs text-gray-400">详见「工具清单」</div>
          </div>
          <div class="rounded-lg border border-gray-100 p-4">
            <div class="mb-1 text-sm font-medium">协议</div>
            <div class="text-xs text-gray-400">MCP streamable-HTTP / stdio（官方 go-sdk）</div>
          </div>
        </div>
      </NCard>

      <!-- 访问令牌 -->
      <NCard v-else-if="section === 'token'" title="访问令牌" :bordered="false" class="card-wrapper">
        <div class="mb-2 text-xs text-gray-500">
          当前登录使用的 Bearer Token（由 xlens.yaml 的 token 配置提供；控制台 JWT 同样可用于 /mcp）
        </div>
        <div class="flex items-center gap-2">
          <div class="min-w-0 flex-1 truncate rounded bg-gray-50 p-2 font-mono text-xs">
            {{ token || '（未登录 / 演示模式）' }}
          </div>
          <NButton size="small" :disabled="!token" @click="copyText(token, 'Token')">复制</NButton>
        </div>
        <div class="mt-2 text-xs text-gray-400">多令牌签发 / 吊销将在用户库落地后提供。</div>
      </NCard>

      <!-- 客户端配置 -->
      <NCard v-else-if="section === 'config'" title="客户端配置片段" :bordered="false" class="card-wrapper">
        <NSpace vertical :size="20">
          <div>
            <div class="mb-1 text-xs font-medium text-gray-500">HTTP（opencode / claude）</div>
            <div class="relative">
              <pre class="overflow-auto rounded bg-gray-50 p-3 font-mono text-xs leading-relaxed">{{ httpSnippet }}</pre>
              <NButton size="tiny" class="absolute right-2 top-2" @click="copyText(httpSnippet, 'HTTP 配置')">复制</NButton>
            </div>
          </div>
          <div>
            <div class="mb-1 text-xs font-medium text-gray-500">Stdio（本地）</div>
            <div class="relative">
              <pre class="overflow-auto rounded bg-gray-50 p-3 font-mono text-xs leading-relaxed">{{ stdioSnippet }}</pre>
              <NButton size="tiny" class="absolute right-2 top-2" @click="copyText(stdioSnippet, 'Stdio 配置')">复制</NButton>
            </div>
          </div>
        </NSpace>
      </NCard>

      <!-- 工具清单 -->
      <NCard v-else title="可用工具" :bordered="false" class="card-wrapper">
        <div class="grid grid-cols-1 gap-4 md:grid-cols-2 lg:grid-cols-3">
          <div v-for="g in toolGroups" :key="g.label" class="rounded-lg border border-gray-100 p-3">
            <div class="mb-2 flex items-center justify-between">
              <span class="text-xs font-medium text-gray-500">{{ g.label }}</span>
              <span class="font-mono text-xs text-gray-400 tabular-nums">{{ g.tools.length }}</span>
            </div>
            <div class="flex flex-wrap gap-1">
              <NTag v-for="t in g.tools" :key="t" size="tiny" :bordered="false" class="font-mono">{{ t }}</NTag>
            </div>
          </div>
        </div>
      </NCard>
    </div>
  </div>
</template>

<style scoped></style>
