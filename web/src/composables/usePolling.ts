import { onActivated, onDeactivated, onUnmounted, ref } from 'vue';

interface Options {
  /** polling interval in ms */
  interval?: number;
  /** start immediately (onMounted) */
  immediate?: boolean;
  /** return true to stop polling (e.g. scan reached a terminal state) */
  stopWhen?: () => boolean;
}

/**
 * Single-flight poller for live scan/task views.
 *
 * Unlike a bare setInterval it never overlaps requests, stops while the
 * document is hidden or the keep-alive view is deactivated, and halts as
 * soon as `stopWhen` reports a terminal state.
 */
export function usePolling(fn: () => Promise<void> | void, options: Options = {}) {
  const interval = options.interval ?? 5000;
  const running = ref(false);
  const stopped = ref(false);
  let timer: ReturnType<typeof setTimeout> | null = null;
  let active = true;

  function clear() {
    if (timer) {
      clearTimeout(timer);
      timer = null;
    }
  }

  function schedule() {
    clear();
    if (stopped.value || !active) return;
    timer = setTimeout(tick, interval);
  }

  async function tick() {
    if (stopped.value || !active) return;
    if (document.hidden) {
      schedule();
      return;
    }
    if (running.value) {
      schedule();
      return;
    }
    running.value = true;
    try {
      await fn();
    } finally {
      running.value = false;
    }
    if (options.stopWhen?.()) {
      stopped.value = true;
      clear();
      return;
    }
    schedule();
  }

  function start() {
    stopped.value = false;
    active = true;
    schedule();
  }

  function stop() {
    stopped.value = true;
    clear();
  }

  function refresh() {
    clear();
    void tick();
  }

  function onVisibility() {
    if (!document.hidden && !stopped.value) refresh();
  }

  if (options.immediate !== false) {
    active = true;
    void tick();
    document.addEventListener('visibilitychange', onVisibility);
  }

  onActivated(() => {
    if (stopped.value) return;
    active = true;
    refresh();
  });
  onDeactivated(() => {
    active = false;
    clear();
  });
  onUnmounted(() => {
    stop();
    document.removeEventListener('visibilitychange', onVisibility);
  });

  return { start, stop, refresh, running, stopped };
}
