import { describe, expect, it } from 'vitest'
import {
  estimateReasonText,
  SCAN_CREATE_COPY,
  strategyDescription,
} from './utils'

/**
 * 扫描策略与新建页文案面向普通用户：不暴露内部工具名、英文缩写，
 * 也不出现 AI/模型相关表述。
 */
const FORBIDDEN =
  /AI|模型|nuclei|dast|fuzzing|sqli|xss|ssrf|subfinder|httpx|katana|naabu|fingerprintx|tlsx|apiextract/i

describe('扫描策略说明', () => {
  it.each(['subdomain', 'web', 'network', 'full', 'tls', 'vuln', 'unknown'])(
    '%s 有清晰且不含内部术语的说明',
    (name) => {
      const text = strategyDescription(name)

      expect(text.length).toBeGreaterThan(0)
      expect(text).not.toMatch(FORBIDDEN)
      expect(text).not.toMatch(/[（）()]/)
    }
  )
})

describe('新建扫描页固定文案', () => {
  it.each(Object.entries(SCAN_CREATE_COPY))(
    '%s 不含 AI/模型或内部工具名',
    (_key, value) => {
      expect(value.length).toBeGreaterThan(0)
      expect(value).not.toMatch(FORBIDDEN)
    }
  )

  it('深度注入检测说明清楚交代动作、依赖与影响', () => {
    const text = SCAN_CREATE_COPY.dastDescription

    expect(text).toContain('爬取网站中的参数链接')
    expect(text).toContain('SQL 注入')
    expect(text).toContain('服务端请求伪造')
    expect(text).toContain('需要漏洞模板')
    expect(text).toContain('扫描时间和请求量会明显增加')
  })

  it('范围预估原因转换为中文行动提示', () => {
    expect(estimateReasonText(undefined)).toBe('')
    expect(
      estimateReasonText([
        'addresses 16777216 exceeds max_addresses 1048576',
        'targets 257 exceeds max_targets 256',
      ])
    ).toBe('地址数超过当前上限；目标数超过当前上限。')
    expect(estimateReasonText(['asn targets require resolution'])).toBe(
      '包含需要先解析的网段目标。'
    )
    expect(estimateReasonText(['unknown backend reason'])).toBe(
      '目标范围超过当前限制，建议缩小范围或确认后继续。'
    )
  })
})
