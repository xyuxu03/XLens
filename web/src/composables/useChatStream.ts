import { onBeforeUnmount, ref } from 'vue';
import { streamAIChat } from '@/service/api/ai';

export interface ChatTurnHandlers {
  /** 增量答案文本（同一轮可能回调多次）。 */
  onDelta: (text: string) => void;
  /** 一个工具调用执行完成。 */
  onToolCall: (call: Api.AI.ChatToolCall) => void;
  /** 本轮结束，附带完整响应。 */
  onDone: (response: Api.AI.ChatResponse) => void;
  /** 本轮失败（网络、模型、服务端 error 事件）。 */
  onError: (message: string) => void;
}

/**
 * 单轮流式对话的状态机。
 *
 * 负责：并发保护（同一时刻只允许一轮）、取消（切页面/点停止时中断连接）、
 * 把 SSE 事件分发给视图层。视图只关心"往消息列表里追加什么"。
 */
export function useChatStream() {
  const streaming = ref(false);
  let controller: AbortController | null = null;

  async function send(request: Api.AI.ChatRequest, handlers: ChatTurnHandlers) {
    if (streaming.value) return;
    streaming.value = true;
    controller = new AbortController();

    try {
      await streamAIChat(request, {
        signal: controller.signal,
        onEvent: event => {
          switch (event.type) {
            case 'delta':
              if (event.text) handlers.onDelta(event.text);
              break;
            case 'tool':
              if (event.tool_call) handlers.onToolCall(event.tool_call);
              break;
            case 'done':
              if (event.response) handlers.onDone(event.response);
              break;
            case 'error':
              handlers.onError(event.error || '对话失败');
              break;
          }
        }
      });
    } catch (error) {
      // 主动取消不算错误，也不弹提示。
      if (controller?.signal.aborted) return;
      handlers.onError(error instanceof Error ? error.message : String(error));
    } finally {
      streaming.value = false;
      controller = null;
    }
  }

  /** 中断当前轮次：后端随请求上下文取消模型调用。 */
  function stop() {
    controller?.abort();
    controller = null;
    streaming.value = false;
  }

  onBeforeUnmount(stop);

  return { streaming, send, stop };
}
