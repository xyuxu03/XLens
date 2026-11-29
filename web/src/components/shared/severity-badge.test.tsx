import { describe, expect, it } from 'vitest'
import { render } from 'vitest-browser-react'
import { toSeverity } from './severity'
import { SeverityBadge } from './severity-badge'

describe('SeverityBadge', () => {
  it.each([
    ['critical', '严重'],
    ['high', '高危'],
    ['medium', '中危'],
    ['low', '低危'],
    ['info', '信息'],
  ])(
    'renders severity "%s" with an icon and label',
    async (severity, label) => {
      const { getByText } = await render(<SeverityBadge severity={severity} />)

      await expect.element(getByText(label)).toBeInTheDocument()
      expect(
        document.querySelector(`[data-severity='${severity}']`)
      ).not.toBeNull()
    }
  )

  it('falls back to an unknown badge for unmapped values', async () => {
    const { getByText } = await render(<SeverityBadge severity='nope' />)

    await expect.element(getByText('未知')).toBeInTheDocument()
    expect(document.querySelector("[data-severity='unknown']")).not.toBeNull()
  })

  it('matches known severities case-insensitively', async () => {
    const { getByText } = await render(<SeverityBadge severity='CRITICAL' />)

    await expect.element(getByText('严重')).toBeInTheDocument()
  })

  describe('toSeverity', () => {
    it('trims and lowercases known values', () => {
      expect(toSeverity(' HIGH ')).toBe('high')
    })

    it('returns unknown for unmapped values', () => {
      expect(toSeverity('extreme')).toBe('unknown')
    })
  })
})
