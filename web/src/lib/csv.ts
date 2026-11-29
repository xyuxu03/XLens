/**
 * CSV 单元格编码（含表格公式中和）。
 *
 * 仅双引号包裹不够：Excel 等表格软件会把以 = + - @ 或制表符/换行开头的
 * 带引号单元格按公式解析。资产/范围值可能来自被扫描站点而非可信输入，
 * 攻击者构造的 `=HYPERLINK(...)` 会在用户打开导出文件时触发外呼。
 * 对命中公式触发字符的值加单引号前缀（表格软件显示时剥离），并中和
 * 可能破坏引号包裹的控制字符。
 */
const FORMULA_TRIGGERS = new Set(['=', '+', '-', '@', '\t', '\r', '\n'])

export function csvCell(value: unknown): string {
  let s = String(value ?? '')
  if (s.length > 0 && FORMULA_TRIGGERS.has(s[0]!)) {
    s = `'${s}`
  }
  s = s.replace(/[\t\r\n]/g, ' ')
  return `"${s.replace(/"/g, '""')}"`
}

/** 触发浏览器下载一个 UTF-8 CSV 文件；rows 为原始单元格，编码由 csvCell 统一处理 */
export function downloadCsv(filename: string, rows: unknown[][]): void {
  const csv = rows.map((row) => row.map(csvCell).join(',')).join('\n')
  const blob = new Blob([`\uFEFF${csv}`], { type: 'text/csv;charset=utf-8' })
  const url = URL.createObjectURL(blob)
  const anchor = document.createElement('a')
  anchor.href = url
  anchor.download = filename
  anchor.click()
  URL.revokeObjectURL(url)
}
