<script setup lang="ts">
import { computed, onMounted, reactive, ref } from 'vue';
import { fetchAIConfig, fetchAIModels, testAIConfig, updateAIConfig } from '@/service/api';

/**
 * AI 助手配置。模型字段用「一键获取模型」从当前填写的端点拉目录，未保存的
 * draft 也会生效；选不到就手动输入。人物设定与超时参数独立成卡。
 */
const config = reactive<Api.AI.Config>({
  enabled: false,
  provider: 'openai',
  base_url: 'https://api.openai.com/v1',
  model: '',
  api_key: '',
  timeout_seconds: 60,
  max_output_tokens: 2048,
  allow_private: false,
  persona: ''
});
const loading = ref(false);
const saving = ref(false);
const testing = ref(false);
const testMessage = ref('');
const testFailed = ref(false);
const apiKeySet = ref(false);

// ---- 一键获取模型 ----------------------------------------------------------
const discovering = ref(false);
const discovered = ref<Api.AI.DiscoveredModel[]>([]);
const discoverError = ref('');

function fmtTokens(n?: number) {
  if (!n) return '';
  if (n >= 1_000_000) return `${(n / 1_000_000).toFixed(n % 1_000_000 ? 2 : 0)}M`;
  if (n >= 1000) return `${Math.round(n / 1000)}K`;
  return String(n);
}

function errorText(error: unknown) {
  const e = error as { msg?: string; message?: string } | null;
  return e?.msg || e?.message || '请求失败';
}

const modelOptions = computed(() =>
  discovered.value.map(m => {
    const caps = [fmtTokens(m.context_window) && `${fmtTokens(m.context_window)} 上下文`, fmtTokens(m.max_tokens) && `${fmtTokens(m.max_tokens)} 输出`]
      .filter(Boolean)
      .join(' · ');
    return { label: caps ? `${m.id} · ${caps}` : m.id, value: m.id };
  })
);

async function discoverModels() {
  if (!config.base_url.trim()) {
    window.$message?.warning('请先填写 Base URL');
    return;
  }
  discovering.value = true;
  discoverError.value = '';
  // 用表单当前值，含还没保存的 key，去问端点，而不是已保存的配置
  const { data, error } = await fetchAIModels({
    base_url: config.base_url.trim(),
    api_key: (config.api_key || '').trim() || undefined,
    allow_private: config.allow_private
  });
  discovering.value = false;
  if (error || !data) {
    discovered.value = [];
    const msg = (error as { msg?: string; message?: string } | null)?.msg || (error as { message?: string } | null)?.message;
    discoverError.value = msg || '获取模型列表失败，请检查 Base URL 与 API Key';
    return;
  }
  discovered.value = data.models;
  if (!data.models.length) discoverError.value = '端点返回了空的模型列表';
  else window.$message?.success(`已从端点获取 ${data.models.length} 个模型`);
}

async function loadConfig() {
  loading.value = true;
  const { data, error } = await fetchAIConfig();
  if (!error && data) {
    config.enabled = data.enabled;
    config.provider = data.provider;
    config.base_url = data.base_url;
    config.model = data.model;
    config.timeout_seconds = data.timeout_seconds;
    config.max_output_tokens = data.max_output_tokens;
    config.allow_private = data.allow_private ?? false;
    config.persona = data.persona || '';
    apiKeySet.value = data.api_key_set;
  }
  loading.value = false;
}

async function saveConfig(showMessage = true) {
  saving.value = true;
  const payload: Api.AI.Config = { ...config, api_key: config.api_key || undefined };
  const { data, error } = await updateAIConfig(payload);
  saving.value = false;
  if (error || !data) {
    const msg = errorText(error);
    testFailed.value = true;
    testMessage.value = msg;
    window.$message?.error(msg);
    return false;
  }
  apiKeySet.value = data.api_key_set;
  config.api_key = '';
  if (showMessage) window.$message?.success('AI 配置已保存');
  return true;
}

async function testConnection() {
  if (!(await saveConfig(false))) return;
  testing.value = true;
  testMessage.value = '';
  testFailed.value = false;
  const { data, error } = await testAIConfig();
  testing.value = false;
  if (error) {
    testFailed.value = true;
    testMessage.value = errorText(error);
    return;
  }
  testMessage.value = data?.content || '连接成功';
  window.$message?.success('模型连接成功');
}

onMounted(() => void loadConfig());
</script>

<template>
  <div class="flex flex-col gap-16px max-w-1200px">
    <NCard title="模型服务" size="small" :segmented="{ content: true }" class="xl-panel">
      <NSpin :show="loading">
        <NForm label-placement="top" :show-feedback="false" class="flex flex-col gap-12px">
          <NFormItem label="启用 AI">
            <div class="flex-y-center gap-8px">
              <NSwitch v-model:value="config.enabled" />
              <span class="text-xs text-secondary">启用后「AI 对话」才会调用所配置的模型端点</span>
            </div>
          </NFormItem>
          <NFormItem label="Base URL">
            <NInputGroup>
              <NInput v-model:value="config.base_url" class="font-mono" placeholder="http://127.0.0.1:11434/v1 或 https://api.openai.com/v1" />
              <NButton :loading="discovering" @click="discoverModels">获取模型</NButton>
            </NInputGroup>
          </NFormItem>
          <NFormItem label="API Key">
            <NInput
              v-model:value="config.api_key"
              type="password"
              show-password-on="click"
              :placeholder="apiKeySet ? '已配置，留空保持不变' : '本地无鉴权端点可留空'"
            />
          </NFormItem>
          <NFormItem label="模型">
            <NSelect
              :value="config.model || null"
              :options="modelOptions"
              filterable
              tag
              clearable
              :placeholder="discovered.length ? '从端点目录中选择，或直接输入模型 ID' : '模型 ID，可点「获取模型」从端点目录选择'"
              @update:value="config.model = $event ?? ''"
            />
          </NFormItem>
          <NAlert v-if="discoverError" type="warning" :bordered="false">{{ discoverError }}</NAlert>
          <div v-if="discovered.length" class="flex items-center gap-2 text-xs text-secondary">
            <SvgIcon icon="mdi:check-circle-outline" class="text-success" />
            已就绪：在下拉框按关键字筛选模型，或直接输入自定义 ID
          </div>
        </NForm>
        <div
          v-if="testMessage"
          class="mt-12px rounded p-8px font-mono text-xs"
          :class="testFailed ? 'bg-[rgb(var(--error-color) / 0.06)] text-error' : 'bg-[rgb(var(--success-color) / 0.08)] text-success'"
        >
          {{ testMessage }}
        </div>
      </NSpin>

      <div class="border-t border-[var(--xl-border)] pt-16px text-sm font-600">运行参数</div>
      <NForm label-placement="top" :show-feedback="false" class="flex flex-col gap-12px">
        <div class="grid grid-cols-1 gap-12px sm:grid-cols-2">
          <NFormItem label="单次调用超时 秒">
            <NInputNumber v-model:value="config.timeout_seconds" :min="5" :max="600" class="w-full" />
          </NFormItem>
          <NFormItem label="单次输出 Token 上限">
            <NInputNumber v-model:value="config.max_output_tokens" :min="128" :max="32768" class="w-full" />
          </NFormItem>
        </div>
        <NFormItem label="允许私网模型端点">
          <div class="flex-y-center gap-8px">
            <NSwitch v-model:value="config.allow_private" />
            <span class="text-xs text-secondary">仅限受控本地模型。默认阻断回环、私网、link-local 和云元数据地址；更换端点 origin 后需重新输入 API Key。</span>
          </div>
        </NFormItem>
        <NFormItem label="人物设定 · 对话角色卡">
          <div class="flex w-full flex-col gap-8px">
            <NInput
              v-model:value="config.persona"
              type="textarea"
              :autosize="{ minRows: 4, maxRows: 10 }"
              maxlength="1300"
              show-count
              placeholder="留空使用默认助手风格。自定义示例：你叫小鲸，是一只生活在深海数据中心的鲸鱼娘，自称小鲸，句尾带波浪号～，把子域名叫做小鱼苗…"
            />
            <span class="text-xs text-secondary">仅影响「AI 对话」的语气与风格，不影响工具调用与平台数据；至多约 1300 字。</span>
          </div>
        </NFormItem>
      </NForm>

      <div class="mt-16px flex items-center justify-end gap-8px border-t border-[var(--xl-border)] pt-16px">
        <NButton :loading="testing" @click="testConnection">测试连接</NButton>
        <NButton type="primary" :loading="saving" @click="saveConfig()">保存配置</NButton>
      </div>
    </NCard>
  </div>
</template>
