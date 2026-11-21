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
 *
 * 每轮捕获自己的 controller 和递增 runId，只允许当前轮次修改共享状态。
 * 这防止"停止后立即重发"竞态：旧轮的 catch/finally 不再覆盖新轮的
 * streaming/controller 状态。
 */
export function useChatStream() {
  const streaming = ref(false);
  // currentController is the controller of the most recent send. Each send
  // captures its own controller; only the latest run may clear streaming.
  let currentController: AbortController | null = null;
  let runId = 0;

  async function send(request: Api.AI.ChatRequest, handlers: ChatTurnHandlers) {
    if (streaming.value) return;
    streaming.value = true;
    const myRunId = ++runId;
    const controller = new AbortController();
    currentController = controller;

    try {
      await streamAIChat(request, {
        signal: controller.signal,
        onEvent: event => {
          // Only the current run dispatches events; a stale run whose
          // promise settled after a new send started is ignored.
          if (myRunId !== runId) return;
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
      // Stale run: do not touch shared state.
      if (myRunId !== runId) return;
      // Active cancellation (stop() or unmount) is not an error.
      if (controller.signal.aborted) return;
      handlers.onError(error instanceof Error ? error.message : String(error));
    } finally {
      // Only the current run clears the streaming flag. A stale run that
      // settled after a new send started must not reset streaming (the new
      // run owns it now).
      if (myRunId === runId) {
        streaming.value = false;
        if (currentController === controller) {
          currentController = null;
        }
      }
    }
  }

  /** 中断当前轮次：后端随请求上下文取消模型调用。 */
  function stop() {
    if (currentController) {
      currentController.abort();
      // Do not null currentController here: the running send's finally
      // checks `currentController === controller` to decide cleanup.
    }
    streaming.value = false;
  }

  onBeforeUnmount(stop);

  return { streaming, send, stop };
}
