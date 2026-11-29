import { describe, expect, it } from 'vitest';
import { safeHttpUrl } from './url';

describe('safeHttpUrl', () => {
  it.each(['http://example.com/advisory', 'https://example.com/template.yaml'])('allows %s', value => {
    expect(safeHttpUrl(value)).toBe(value);
  });

  it.each([
    'javascript:alert(1)',
    'data:text/html,<script>alert(1)</script>',
    'file:///etc/passwd',
    'vbscript:msgbox(1)',
    '//example.com/protocol-relative',
    'not a url',
    ''
  ])('rejects %s', value => {
    expect(safeHttpUrl(value)).toBeNull();
  });
});
