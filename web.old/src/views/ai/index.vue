<script setup lang="ts">
import { nextTick, onMounted, ref } from 'vue';
import { clearAIChatMessages, fetchAIChatMessages, fetchAIConfig } from '@/service/api';
import { useChatStream } from '@/composables/useChatStream';
import AIWorkbench from '@/components/custom/ai/ai-workbench.vue';

/**
 * AI 对话：DeepSeek 风格的单页聊天。
 * 助手为意图路由——可在服务端绑定的项目上下文中发起侦察、查询资产；
 * 人物设定 persona 与模型端点统一在 系统设置 → AI 配置 中维护。
 *
 * 回复走 SSE 流式渲染：工具调用完成即上屏，答案逐字追加，避免整段等待。
 */
interface ChatItem {
  role: 'user' | 'assistant';
  content: string;
  toolCalls?: Api.AI.ChatToolCall[];
  /** 失败回包以错误样式展示，不与正常助手消息混淆 */
  error?: boolean;
}

const enabled = ref(false);
const activeTab = ref('chat');

const messages = ref<ChatItem[]>([]);
const input = ref('');
const listRef = ref<HTMLElement>();

const { streaming, send: sendTurn, stop } = useChatStream();

const suggestions = [
  { icon: 'mdi:radar', text: '对 example.com 发起一次 full 侦察' },
  { icon: 'mdi:web', text: '当前项目有哪些 Web 资产？' },
  { icon: 'mdi:bug-outline', text: '项目里发现了哪些漏洞？' },
  { icon: 'mdi:counter', text: '给我一个资产数量概览' }
];

function scrollToBottom() {
  void nextTick(() => {
    const el = listRef.value;
    if (el) el.scrollTop = el.scrollHeight;
  });
}

function formatToolArgs(call: Api.AI.ChatToolCall) {
  try {
    return JSON.stringify(call.args);
  } catch {
    return String(call.args);
  }
}

async function send(text = input.value) {
  const message = text.trim();
  if (!message || streaming.value) return;
  if (!enabled.value) {
    window.$message?.warning('请先在 系统设置 → AI 配置 中启用并保存模型配置');
    return;
  }

  // 历史只带已完成的轮次（后端会追加本条消息），避免把空占位发过去。
  const history: Api.AI.ChatMessage[] = messages.value
    .filter(item => item.content.trim())
    .slice(-20)
    .map(item => ({ role: item.role, content: item.content }));

  messages.value.push({ role: 'user', content: message });
  input.value = '';
  messages.value.push({ role: 'assistant', content: '' });
  // 取回数组里的响应式代理，后续增量才能触发视图更新。
  const assistant = messages.value[messages.value.length - 1];
  assistant.toolCalls = [];
  scrollToBottom();

  await sendTurn(
    { message, history },
    {
      onDelta: delta => {
        assistant.content += delta;
        scrollToBottom();
      },
      onToolCall: call => {
        assistant.toolCalls = [...(assistant.toolCalls ?? []), call];
        scrollToBottom();
      },
      onDone: response => {
        // done 事件里的 answer 是权威全文；增量被截断时以它为准。
        assistant.content =
          response.answer ||
          (response.run.status === 'waiting_approval' ? '写操作已生成，等待人工审批；审批前不会执行。' : assistant.content) ||
          '没有返回内容';
        assistant.toolCalls = response.tool_calls;
        if (response.run.status === 'waiting_approval') {
          window.$message?.warning('写操作已暂停，请到「分析、审批与候选」中人工审批');
          window.dispatchEvent(new Event('xlens:ai-refresh'));
        }
        scrollToBottom();
      },
      onError: error => {
        assistant.content = `本轮对话失败：${error}`;
        assistant.error = true;
        scrollToBottom();
      }
    }
  );
}

// 中文输入法选字阶段回车不应触发发送
function onEnterKeydown(e: KeyboardEvent) {
  if (e.isComposing) return;
  e.preventDefault();
  void send();
}

async function clearChat() {
  stop();
  const { error } = await clearAIChatMessages();
  if (error) {
    window.$message?.error('清空失败，请稍后重试');
    return;
  }
  messages.value = [];
}

// 对话记录持久化在服务端：刷新后恢复，只有「清空对话」会删除。
async function loadHistory() {
  const { data, error } = await fetchAIChatMessages();
  if (error || !data) return;
  messages.value = data.items.map(item => ({
    role: item.role,
    content: item.content,
    toolCalls: item.tool_calls,
    error: item.error
  }));
  scrollToBottom();
}

onMounted(async () => {
  await loadHistory();
  const cfgRes = await fetchAIConfig();
  if (!cfgRes.error && cfgRes.data) {
    enabled.value = cfgRes.data.enabled;
  }
});
</script>

<template>
  <div class="ai-chat h-full flex flex-col">
    <NTabs v-model:value="activeTab" type="line" class="ai-tabs" :animated="false">
      <NTabPane name="chat" tab="AI 对话">
        <div class="h-full flex flex-col">
          <!-- 清空对话：浮于右上角，不再占用一条横幅的高度 -->
          <div v-if="activeTab === 'chat'" class="ai-chat__clear">
            <NPopconfirm @positive-click="clearChat">
              <template #trigger>
                <NButton size="small" quaternary :disabled="!messages.length">
                  <template #icon><SvgIcon icon="mdi:delete-outline" /></template>
                  清空对话
                </NButton>
              </template>
              清空全部对话记录？
            </NPopconfirm>
          </div>

          <!-- 消息区 -->
          <div ref="listRef" class="ai-chat__scroll min-h-0 flex-1 overflow-y-auto">
            <!-- 空状态 -->
            <div v-if="!messages.length" class="mx-auto flex h-full max-w-[780px] flex-col items-center justify-center gap-5 px-4">
              <div class="h-14 w-14 flex items-center justify-center rounded-2xl bg-[rgb(var(--primary-color) / 0.08)]">
                <SvgIcon icon="mdi:brain" class="text-32px text-primary" />
              </div>
              <div class="text-center">
                <div class="text-lg font-semibold">你好，我是 XLens 操作助手</div>
                <p class="mt-1 text-sm opacity-55">可以帮你发起侦察、查询资产与任务进度，对话覆盖全部项目。</p>
              </div>
              <NAlert v-if="!enabled" type="warning" :bordered="false" class="max-w-[560px]">
                <div class="flex items-center gap-2">
                  <span>尚未启用 AI。请到 系统设置 → AI 配置 中配置模型端点并保存。</span>
                  <NButton size="tiny" type="warning" @click="$router.push('/system-settings/ai')">去配置</NButton>
                </div>
              </NAlert>
              <div class="grid w-full max-w-[560px] grid-cols-1 gap-2 sm:grid-cols-2">
                <button
                  v-for="item in suggestions"
                  :key="item.text"
                  class="flex items-center gap-2 rounded-xl border border-[var(--xl-border)] px-3 py-2.5 text-left text-sm transition-colors hover:border-primary hover:text-primary"
                  @click="send(item.text)"
                >
                  <SvgIcon :icon="item.icon" class="shrink-0 text-16px opacity-60" />
                  {{ item.text }}
                </button>
              </div>
            </div>

            <!-- 消息流 -->
            <div v-else class="mx-auto max-w-[780px] flex flex-col gap-6 px-4 py-6">
              <div v-for="(msg, index) in messages" :key="index">
                <div v-if="msg.role === 'user'" class="flex justify-end">
                  <div class="max-w-[75%] whitespace-pre-wrap break-words rounded-2xl rounded-br-sm bg-primary px-3.5 py-2.5 text-sm leading-6 text-white">
                    {{ msg.content }}
                  </div>
                </div>
                <div v-else class="flex gap-3">
                  <div class="h-8 w-8 shrink-0 flex items-center justify-center rounded-full bg-[rgb(var(--primary-color) / 0.08)]">
                    <SvgIcon icon="mdi:brain" class="text-18px text-primary" />
                  </div>
                  <div class="min-w-0 flex-1 pt-1">
                    <div
                      v-if="msg.error"
                      class="flex items-start gap-8px rounded-8px border border-[rgb(var(--error-color) / 0.3)] bg-[rgb(var(--error-color) / 0.05)] px-12px py-8px text-sm text-error"
                    >
                      <SvgIcon icon="mdi:alert-circle-outline" class="mt-2px shrink-0" />
                      <span class="whitespace-pre-wrap break-words">{{ msg.content }}</span>
                    </div>
                    <template v-else>
                      <MarkdownContent v-if="msg.content" :content="msg.content" />
                      <div v-else class="pt-1"><NSpin size="small" /></div>
                    </template>
                    <NCollapse v-if="msg.toolCalls?.length" class="mt-1.5">
                      <NCollapseItem
                        v-for="(call, callIndex) in msg.toolCalls"
                        :key="callIndex"
                        :title="`工具调用 · ${call.name}`"
                        :name="callIndex"
                      >
                        <div class="flex flex-col gap-1 font-mono text-xs opacity-75">
                          <div class="break-all">参数：{{ formatToolArgs(call) }}</div>
                          <div class="whitespace-pre-wrap break-all">结果：{{ call.result.slice(0, 500) }}</div>
                        </div>
                      </NCollapseItem>
                    </NCollapse>
                  </div>
                </div>
              </div>
            </div>
          </div>

          <!-- 输入坞 -->
          <div class="px-4 pb-3 pt-2">
            <div class="mx-auto max-w-[780px]">
              <div class="ai-composer flex items-end gap-2 px-3 py-2">
                <NInput
                  v-model:value="input"
                  type="textarea"
                  :autosize="{ minRows: 1, maxRows: 6 }"
                  :disabled="streaming"
                  placeholder="输入消息，Enter 发送，Shift+Enter 换行"
                  class="flex-1"
                  @keydown.enter.exact="onEnterKeydown"
                />
                <NButton v-if="streaming" circle size="small" type="error" title="停止生成" @click="stop">
                  <template #icon><SvgIcon icon="mdi:stop" /></template>
                </NButton>
                <NButton
                  v-else
                  type="primary"
                  circle
                  size="small"
                  :disabled="!input.trim() || !enabled"
                  @click="send()"
                >
                  <template #icon><SvgIcon icon="mdi:send" /></template>
                </NButton>
              </div>
            </div>
          </div>
        </div>
      </NTabPane>
      <NTabPane name="workbench" tab="分析、审批与候选">
        <AIWorkbench :enabled="enabled" />
      </NTabPane>
    </NTabs>
  </div>
</template>

<style scoped>
/* 全页颜色走主题 token：换主题色/暗色自动跟随，不再明暗各写一套 */
.ai-chat {
  position: relative;
  background:
    radial-gradient(1100px 480px at 50% -12%, rgb(var(--primary-color) / 0.12), transparent 62%),
    linear-gradient(180deg, rgb(var(--container-bg-color)) 0%, color-mix(in srgb, rgb(var(--container-bg-color)) 94%, rgb(var(--primary-color))) 100%);
}

.ai-chat__clear {
  position: absolute;
  top: 8px;
  right: 16px;
  z-index: 2;
}

.ai-chat__scroll {
  scrollbar-gutter: stable;
}

.ai-tabs {
  height: 100%;
  display: flex;
  flex-direction: column;
}

.ai-tabs :deep(.n-tabs-nav) {
  padding: 0 16px;
}

.ai-tabs :deep(.n-tabs-pane-wrapper) {
  flex: 1;
  min-height: 0;
}

.ai-tabs :deep(.n-tab-pane) {
  height: 100%;
}

.ai-composer {
  border: 1px solid var(--xl-border-strong);
  border-radius: 18px;
  background: color-mix(in srgb, rgb(var(--container-bg-color)) 88%, transparent);
  box-shadow:
    0 1px 2px rgb(15 23 42 / 4%),
    0 14px 36px rgb(var(--primary-color) / 0.08);
  backdrop-filter: blur(14px);
  transition:
    border-color 0.18s ease,
    box-shadow 0.18s ease;
}

.ai-composer:focus-within {
  border-color: rgb(var(--primary-color) / 0.45);
  box-shadow:
    0 1px 2px rgb(15 23 42 / 4%),
    0 16px 40px rgb(var(--primary-color) / 0.12);
}

.ai-composer :deep(.n-input) {
  background: transparent;
}

.ai-composer :deep(.n-input__border),
.ai-composer :deep(.n-input__state-border) {
  display: none;
}
</style>
