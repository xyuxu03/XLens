/**
 * Copy text with an insecure-context fallback.
 *
 * navigator.clipboard only exists in secure contexts (HTTPS / localhost).
 * Plain-HTTP LAN deployments (http://192.168.x.x:8080) leave it undefined
 * in Firefox and Chrome — the copy buttons silently did nothing. The
 * fallback is fully synchronous (textarea + select + execCommand) so it
 * stays inside the user-gesture call stack; it must NEVER run after an
 * await, or the gesture is consumed and execCommand fails.
 */

/** Synchronous legacy copy — call directly from a click handler. */
export function copyTextSync(text: string): boolean {
  const ta = document.createElement('textarea');
  ta.value = text;
  ta.setAttribute('readonly', '');
  // Keep the textarea inside the viewport, hidden by opacity only:
  // Firefox's execCommand('copy') can fail for off-screen selections.
  ta.style.position = 'fixed';
  ta.style.top = '0';
  ta.style.left = '0';
  ta.style.opacity = '0';
  document.body.appendChild(ta);
  ta.focus();
  ta.select();
  // execCommand('copy') 在部分浏览器（HTTP 非安全上下文的 Firefox/Chrome）上
  // 返回 true 但不实际写系统剪贴板。解法（XShell 实测可用）：注册 copy 事件
  // handler，用 clipboardData.setData 显式写入——这是 copy 事件的底层机制，
  // execCommand 只负责触发它。仍是同步调用栈，不丢用户手势。
  let wrote = false;
  const handler = (e: ClipboardEvent) => {
    e.preventDefault();
    e.clipboardData?.setData('text/plain', text);
    wrote = true;
  };
  document.addEventListener('copy', handler, true);
  let ok = false;
  try {
    ok = document.execCommand('copy');
  } catch {
    ok = false;
  }
  document.removeEventListener('copy', handler, true);
  document.body.removeChild(ta);
  // 事件写入成功 = 系统剪贴板确实被写了（比 execCommand 返回值更可信）；
  // execCommand 返回 true 兜底（jsdom 等测试环境不派发 copy 事件）。
  return ok || wrote;
}

/**
 * Unified copy entry: secure context uses the async Clipboard API;
 * otherwise the synchronous fallback (which runs before the first await,
 * preserving the user gesture). The async path never falls back — an
 * execCommand after an await has already lost the gesture.
 */
export async function copyToClipboard(text: string): Promise<boolean> {
  if (window.isSecureContext && navigator.clipboard) {
    try {
      await navigator.clipboard.writeText(text);
      return true;
    } catch {
      return false;
    }
  }
  return copyTextSync(text);
}
