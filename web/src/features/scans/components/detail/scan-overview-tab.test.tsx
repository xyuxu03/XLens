import { describe, expect, it } from 'vitest'
import { render } from 'vitest-browser-react'
import { ScanOverviewTab } from './scan-overview-tab'

function makeScan(
  overrides: Partial<Api.Scan.ScanDetail> = {}
): Api.Scan.ScanDetail {
  return {
    id: 'scan_1',
    seq: 1,
    project_id: 'project-1',
    target_set_id: 'target-1',
    name: '主任务',
    pipeline: 'web',
    status: 'running',
    progress: {
      total_jobs: 20,
      queued: 5,
      leased: 1,
      running: 2,
      done: 8,
      failed: 1,
      cancelled: 3,
      findings: 4,
    },
    created_at: '2026-01-01T00:00:00Z',
    stages: [],
    ...overrides,
  }
}

describe('ScanOverviewTab', () => {
  it('shows the authoritative target total and loaded count', async () => {
    const { getByText } = await render(
      <ScanOverviewTab
        scan={makeScan({ target_count: 501 })}
        targets={{
          target_set: { id: 'target-1', count: 501 },
          targets: [{ value: 'a.example.com' }],
          from_seq: 0,
          next_seq: 200,
          loaded: 200,
          has_more: true,
        }}
        summary={{
          scan_id: 'scan_1',
          asset_counts: { webapp: 2, subdomain: 1 },
          progress: {
            total_jobs: 20,
            done: 8,
            failed: 1,
            findings: 4,
          },
        }}
        projectName='示例项目'
      />
    )

    await expect
      .element(getByText('共 501 个，已加载 200 个'))
      .toBeInTheDocument()
    await expect.element(getByText('共 3 个资产')).toBeInTheDocument()
  })

  it('does not show fake zeros when the summary is unavailable', async () => {
    const { getByText, container } = await render(
      <ScanOverviewTab
        scan={makeScan({ status: 'paused' })}
        summaryError={new Error('summary failed')}
        projectName='示例项目'
      />
    )

    expect(container.textContent).toContain('资产类型统计暂不可用')
    await expect
      .element(getByText('已暂停', { exact: true }))
      .toBeInTheDocument()
    expect(container.textContent).toContain('—')
  })

  it('shows counting state when live progress total is unknown', async () => {
    const { getByText, container } = await render(
      <ScanOverviewTab
        scan={makeScan({
          status: 'pending',
          progress: {
            total_jobs: 0,
            queued: 0,
            leased: 0,
            running: 0,
            done: 0,
            failed: 0,
            cancelled: 0,
            findings: 0,
          },
        })}
        projectName='示例项目'
      />
    )

    expect(container.textContent).toContain('统计中')
    await expect.element(getByText('资产统计暂不可用')).toBeInTheDocument()
    expect(container.textContent).toContain('—')
  })
})
