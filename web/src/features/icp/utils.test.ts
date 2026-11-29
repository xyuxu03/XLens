import { beforeEach, describe, expect, it } from 'vitest'
import {
  clearRecentQueries,
  icpRecordCsvRows,
  ICP_QUERY_TYPE_LABELS,
  ICP_STATUS_LABELS,
  loadRecentQueries,
  rememberRecentQuery,
} from './utils'

describe('icp utils', () => {
  beforeEach(() => {
    localStorage.clear()
  })

  it('maps query types and task statuses to Chinese labels', () => {
    expect(ICP_QUERY_TYPE_LABELS.web).toBe('网站')
    expect(ICP_QUERY_TYPE_LABELS.app).toBe('APP')
    expect(ICP_STATUS_LABELS.running).toBe('运行中')
    expect(ICP_STATUS_LABELS.stopped).toBe('已停止')
  })

  it('flattens ICP records into CSV rows with fallbacks', () => {
    const rows = icpRecordCsvRows([
      {
        domain: '',
        app_name: '示例应用',
        service_name: '',
        unit_name: '示例公司',
        nature_name: '企业',
        service_licence: '沪ICP备00000000号-1',
        main_licence: '沪ICP备00000000号',
        update_record_time: '2026-01-01',
      },
    ])

    expect(rows[0]).toEqual([
      'domain',
      'service_name',
      'unit_name',
      'nature_name',
      'service_licence',
      'main_licence',
      'update_record_time',
    ])
    expect(rows[1]).toEqual([
      '',
      '示例应用',
      '示例公司',
      '企业',
      '沪ICP备00000000号-1',
      '沪ICP备00000000号',
      '2026-01-01',
    ])
  })

  it('remembers recent queries without duplicates and caps at 8', () => {
    for (let index = 0; index < 10; index += 1) {
      rememberRecentQuery(`domain-${index}.com`)
    }
    rememberRecentQuery('domain-5.com')

    const recent = loadRecentQueries()
    expect(recent).toHaveLength(8)
    expect(recent[0]).toBe('domain-5.com')
    expect(new Set(recent).size).toBe(recent.length)
  })

  it('clears recent queries', () => {
    rememberRecentQuery('example.com')
    clearRecentQueries()
    expect(loadRecentQueries()).toEqual([])
  })
})
