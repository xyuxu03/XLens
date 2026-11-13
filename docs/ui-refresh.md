# XLens 控制台 UI 规范（工作台风格 v3）

> 目标：把「Soybean 默认后台」改成「安全运营工作台」的观感——浅灰底 + 白色卡片 +
> 蓝色主色点缀，信息密度高但不拥挤。本文件是**唯一**的视觉规范来源，
> 新增页面请先读这一页，不要另起炉灶。

## 1. 设计令牌

全部定义在 `src/styles/css/workbench.css` 的 `:root` / `.dark` 里。

| 令牌 | 值 | 用途 |
|---|---|---|
| `--xl-surface` | `rgb(var(--container-bg-color))` | 卡片 / 表格底 |
| `--xl-surface-subtle` | 灰白混合 | 表头底色 |
| `--xl-inset` | 灰白混合 | 内嵌块 / 计数胶囊 |
| `--xl-border` | `rgba(148,163,184,.22)` | 1px 分隔线 |
| `--xl-text` | `rgb(var(--base-text-color))` | 主要文字 |
| `--xl-text-secondary` | `#64748b` | 次要文字 |
| `--xl-text-tertiary` | `#94a3b8` | 辅助文字 |
| `--xl-radius-sm/md/lg` | `6 / 8 / 12px` | 控件 / 卡片 / 横幅 |
| `--xl-space-section` | `12px` | 页面纵向节奏 |
| `--xl-control-height` | `32px` | 控件高度 |
| `--xl-shadow` | `0 1px 2px …, 0 5px 18px …` | 浮起卡片 |
| `--xl-primary-soft` 等 | 主色 / 语义色 8~10% | 选中底、状态底 |

### ⚠️ 颜色写法（必须）

主题变量是**空格分隔**的通道值（`79 70 229`），所以：

```css
/* ❌ 无效：空格与逗号混用，整条声明被丢弃 */
background: rgba(var(--primary-color), 0.08);

/* ✅ 正确：CSS Color 4 */
background: rgb(var(--primary-color) / 0.08);
```

这个错误曾导致全站 27 处淡色底 / 渐变 / hover 高亮静默失效，改造时不要再写回旧格式。

## 2. 页面骨架

```
┌ PageHero ─────────────────────────────────────────────┐
│ [图标] 标题                              [页面级操作]  │
│        一句话说明                                       │
│ [统计卡][统计卡][统计卡][统计卡]                        │
└───────────────────────────────────────────────────────┘
┌ 筛选栏 .xl-filter-bar--card ──────────────────────────┐
│ [项目▾][状态▾][搜索……]              [刷新][重置][新建]  │
└───────────────────────────────────────────────────────┘
┌ 数据区 .xl-data-region ────────────────────────────────┐
│ 表头 + 行                                              │
└───────────────────────────────────────────────────────┘
┌ 分页 .xl-pagination ───────────────────────────────────┘
```

- 页面根节点用 `.xl-page`（纵向 flex + 12px 间距）。
- 标题区**统一用 `PageHero`**（`src/components/custom/layout/page-hero.vue`），
  标题单独占一行，统计卡在第二行，避免统计卡把标题挤成省略号。
- 统计卡的数值必须是**真实接口数据**；没有历史快照就不要造 `↑12%` 环比和迷你折线。

### PageHero 用法

```vue
<PageHero
  title="任务管理"
  description="统一管理扫描任务，实时掌握任务状态与进度"
  icon="mdi:clipboard-text-clock-outline"
  :stats="heroStats"
  @stat-click="onStatClick"
>
  <template #actions>
    <NButton size="small" type="primary">新建任务</NButton>
  </template>
</PageHero>
```

`HeroStat`：`{ icon, label, value, delta?, trend?, tone?, points?, clickable?, active? }`。
`tone` 取 `primary | info | success | warning | error | default`；`clickable` 的卡才绑点击。

## 3. 公共组件

| 组件 | 路径 | 用途 |
|---|---|---|
| `PageHero` | `components/custom/layout/page-hero.vue` | 页头 + 指标卡 |
| `FilterBar` | `components/custom/ui/filter-bar.vue` | 查询 / 筛选栏 |
| `SectionCard` | `components/custom/ui/section-card.vue` | 仪表盘区块卡 |
| `StatusTag` | `components/custom/ui/status-tag.vue` | 圆点 + 文字状态 |
| `EmptyState` | `components/custom/ui/empty-state.vue` | 专业空状态 |

**不要**为了组件化而过度抽象：只有一个使用场景时直接写模板。

## 4. 控件尺寸

| 控件 | 类 | 宽度 |
|---|---|---|
| 关键词搜索 | `.xl-control-search` | 220px |
| 普通输入 | `.xl-control-input` | 150px |
| 下拉筛选 | `.xl-control-select` | 130px |

三个类同时适配 `.xl-filter-bar`、`.xl-filter-panel`、`.page-header__filters` 三种容器，
并且是**两级选择器**——naive-ui 的 `.n-input:not(.n-input--autosize)` 是 (0,2,0)，
单类 `w-320px` 压不住，会撑满整行并把后面的按钮挤到下一行。

## 5. 弹窗 / 抽屉表单

`.n-modal`、`.n-drawer` 内的 `label-placement="top"` 表单已由全局规则接管：

- 容器 `display:flex; gap:16px`（行距统一）
- 标签与控件之间 4px
- 表单项自身 `margin-bottom: 0`

栅格行距用 `<NGrid :x-gap="16" :y-gap="16">`，不要靠 `NFormItem` 的 margin 堆。

## 6. 表格

- 表头浅灰底、12px、600 字重；正文 13px。
- 状态用「圆点 + 文字」（`StatusTag`），不要实心大色块。
- 进度：细长条 + 右侧 `已发现/总数` 数字。
- 操作列靠右，文字按钮（`quaternary`），危险操作红色。
- 列多时优先合并（策略/目标/所属项目），不要在 1440 宽下出现三列连续省略号。

## 7. 布局外壳

- 侧边栏 208px：白底；菜单项 8px 圆角，选中态 `primary/.09` 底 + 主色文字 + 左侧 3px 主色条；
  一级分组标题 11px 大写灰字。
- 顶栏 56px：面包屑 + 全局搜索 + 圆形图标按钮。
- 多页签 40px：胶囊 Tab（图标 + 标题 + 关闭 ×）。
- 页面内容区内边距 16px。

外壳样式集中在 `src/styles/css/shell.css`，通过 `.xl-sider` / `.xl-header` / `.xl-tabbar`
挂到 `@sa/materials` 的 `AdminLayout` 上。

## 8. 六个核心页面映射

| 页面 | 文件 | 说明 |
|---|---|---|
| 项目管理 | `views/groups/index.vue` | PageHero + 集团/名称筛选 + 资产规模/任务数列 |
| 项目详情 | `views/group-detail/[id].vue` | 概览 / 扫描任务 / 资产 / 项目配置 四 Tab |
| 任务管理 | `views/tasks/index.vue` | 5 项状态统计可点击筛选 + 项目/状态/策略/关键词 |
| 任务详情 | `views/scan-detail/[id].vue` | 进度环 + 8 项执行指标 + 5 Tab |
| ICP 备案 | `views/icp/index.vue` | 查询 / 清空 + 结果统计 + 备案表格 |
| 资产搜索 | `views/asset-search/index.vue` + `components/custom/asset/asset-explorer.vue` | 维度统计卡 + 类型导航 + 搜索/重置/高级筛选/导出/风险巡航 |

实机截图（1440×900）见 `docs/screenshots/ui-refresh/`。

## 9. 页面改造进度

| 页面 | 状态 |
|---|---|
| 业务总览 | ✅ PageHero + SectionCard 栅格 |
| 任务管理 | ✅ |
| 项目管理 | ✅ |
| 任务详情 | ✅ 进度环 + 左右两栏概览 |
| 项目详情 | ✅ 扫描任务为主视图 |
| 资产搜索 | ✅ 维度统计卡 + 可点击切换 |
| 规则与模板库 | ✅ |
| 情报监控 | ✅ |
| ICP 备案 | ✅ |
| 计划与调度 | ✅ |
| 新建任务 | ✅ 分区表单 |
| MCP 中心 | ✅ |
| 资产画像 | ✅ |
| 侧边栏 / 顶栏 / Tab | ✅ |
| 登录页 / 系统设置子页 | ⏳ 保持现状 |
