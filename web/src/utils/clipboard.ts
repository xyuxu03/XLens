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
  let ok = false;
  try {
    ok = document.execCommand('copy');
  } catch {
    ok = false;
  }
  document.body.removeChild(ta);
  return ok;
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
