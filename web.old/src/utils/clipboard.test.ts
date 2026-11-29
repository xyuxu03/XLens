import { afterEach, describe, expect, it, vi } from 'vitest';
import { copyTextSync, copyToClipboard } from './clipboard';

describe('copyTextSync', () => {
  afterEach(() => {
    vi.restoreAllMocks();
    document.body.innerHTML = '';
  });

  it('selects the value and invokes execCommand (sync fallback)', () => {
    const exec = vi.fn().mockReturnValue(true);
    // jsdom does not implement execCommand; stub it.
    (document as unknown as { execCommand: typeof exec }).execCommand = exec;

    const ok = copyTextSync('hello-world');

    expect(ok).toBe(true);
    expect(exec).toHaveBeenCalledWith('copy');
    // the temporary textarea is cleaned up
    expect(document.querySelector('textarea')).toBeNull();
  });

  it('reports failure when execCommand returns false', () => {
    (document as unknown as { execCommand: () => boolean }).execCommand = () => false;
    expect(copyTextSync('nope')).toBe(false);
  });
});

describe('copyToClipboard', () => {
  afterEach(() => {
    vi.restoreAllMocks();
    document.body.innerHTML = '';
  });

  it('uses the async clipboard API in a secure context', async () => {
    const writeText = vi.fn().mockResolvedValue(undefined);
    Object.assign(navigator, { clipboard: { writeText } });
    // jsdom is not a secure context by default; force it.
    Object.defineProperty(window, 'isSecureContext', { value: true, configurable: true });

    const ok = await copyToClipboard('secure-copy');
    expect(ok).toBe(true);
    expect(writeText).toHaveBeenCalledWith('secure-copy');
  });

  it('falls back to execCommand when clipboard API is unavailable', async () => {
    Object.defineProperty(window, 'isSecureContext', { value: false, configurable: true });
    const exec = vi.fn().mockReturnValue(true);
    (document as unknown as { execCommand: typeof exec }).execCommand = exec;

    const ok = await copyToClipboard('fallback-copy');
    expect(ok).toBe(true);
    expect(exec).toHaveBeenCalledWith('copy');
  });
});
