/**
 * 页面尺寸档位。全站弹窗/抽屉/筛选控件宽度只从这里取，
 * 禁止再出现内联 style="width: …px"（docs/ui-guidelines.md 第 3 章）。
 */

/** NModal(preset=card) 宽度：普通表单 / 富内容 / 超宽（更宽请改用抽屉） */
export const MODAL_WIDTH = {
  form: 520,
  rich: 640,
  wide: 760
} as const;

/** NDrawer 宽度：详情查看 / 复杂详情 / 双表级宽详情（监控结果） */
export const DRAWER_WIDTH = {
  detail: 640,
  wide: 800,
  xwide: 960
} as const;

/** 筛选区控件宽度：单选下拉 / 普通输入 / 关键词搜索 */
export const FILTER_WIDTH = {
  select: 140,
  input: 180,
  search: 260
} as const;
