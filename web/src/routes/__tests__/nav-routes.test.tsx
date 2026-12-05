// Route modules import the generated route tree (which is committed), so
// importing them here doubles as a registration smoke test.
import { isRedirect } from '@tanstack/react-router'
import { Route as PageWatchesRoute } from '@/routes/_authenticated/page-watches/index'
import { Route as SensitiveRulesRoute } from '@/routes/_authenticated/sensitive-rules/index'
import { Route as TaskNewRoute } from '@/routes/_authenticated/task-new/index'
import { describe, expect, it } from 'vitest'
import { navigationGroups } from '@/components/layout/data/sidebar-data'

const NAV_URLS = navigationGroups.flatMap((group) =>
  group.items.flatMap((item) =>
    'url' in item ? [item.url] : (item.items ?? []).map((child) => child.url)
  )
)

describe('导航注册', () => {
  it('两个新页面进入现有分组结构（平台组），不重排其他条目', () => {
    expect(NAV_URLS).toContain('/sensitive-rules')
    expect(NAV_URLS).toContain('/page-watches')
    // 现有条目原位保留
    expect(NAV_URLS).toContain('/scans')
    expect(NAV_URLS).toContain('/schedules')
    expect(NAV_URLS).toContain('/assets')
    expect(NAV_URLS).toContain('/endpoints')

    const platform = navigationGroups[0]!.items.map((item) =>
      'url' in item ? item.url : `nested:${(item.items ?? []).length}`
    )
    expect(platform).toEqual([
      '/dashboard',
      '/projects',
      '/scans',
      '/schedules',
      '/page-watches',
      '/assets',
      '/sensitive-rules',
      '/endpoints',
    ])
  })
})

describe('路由 search 契约', () => {
  // 与 schedules/assets 的既有 search 形状一致：optional + catch。缺省键
  // 保持缺省，组件把 undefined 适配为“全局/默认项目”。
  it('/sensitive-rules accepts ?project_id', () => {
    expect(typeof SensitiveRulesRoute.options.validateSearch).toBe('object')
    const schema = SensitiveRulesRoute.options.validateSearch as unknown as {
      parse: (search: unknown) => { project_id?: string }
    }
    expect(schema.parse({})).toEqual({})
    expect(schema.parse({ project_id: 'proj_1' })).toEqual({
      project_id: 'proj_1',
    })
  })

  it('/page-watches accepts ?project_id', () => {
    expect(typeof PageWatchesRoute.options.validateSearch).toBe('object')
    const schema = PageWatchesRoute.options.validateSearch as unknown as {
      parse: (search: unknown) => { project_id?: string }
    }
    expect(schema.parse({})).toEqual({})
    expect(schema.parse({ project_id: 'proj_2' })).toEqual({
      project_id: 'proj_2',
    })
  })

  it('/task-new 保留 query 重定向到 /scans/new', () => {
    const beforeLoad = TaskNewRoute.options.beforeLoad as unknown as (args: {
      location: { searchStr: string }
    }) => void
    let error: unknown
    try {
      beforeLoad({ location: { searchStr: '?project_id=proj_2' } })
    } catch (caught) {
      error = caught
    }
    expect(isRedirect(error)).toBe(true)
    expect((error as { options?: { href?: string } }).options?.href).toBe(
      '/scans/new?project_id=proj_2'
    )
  })
})
