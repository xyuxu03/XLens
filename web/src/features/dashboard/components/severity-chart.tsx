import { memo } from 'react'
import {
  Cell,
  Legend,
  Pie,
  PieChart,
  ResponsiveContainer,
  Tooltip,
} from 'recharts'
import { SEVERITY_LABELS, SEVERITY_ORDER } from '@/components/shared'
import { SEVERITY_COLORS } from '../utils'
import { ChartTooltip } from './chart-tooltip'

type SeverityChartProps = {
  counts: Record<string, number>
  onSelect: (severity: string) => void
}

/** 漏洞严重度环形图；点击扇区下钻到资产中心 */
export const SeverityChart = memo(function SeverityChart({
  counts,
  onSelect,
}: SeverityChartProps) {
  const data = SEVERITY_ORDER.map((severity) => ({
    severity,
    name: SEVERITY_LABELS[severity],
    value: counts[severity] ?? 0,
  }))
  const total = data.reduce((sum, item) => sum + item.value, 0)

  if (!total) {
    return (
      <div className='flex h-[220px] items-center justify-center text-sm text-muted-foreground'>
        暂无漏洞数据
      </div>
    )
  }

  return (
    <ResponsiveContainer width='100%' height={220}>
      <PieChart>
        <Pie
          isAnimationActive={false}
          data={data}
          dataKey='value'
          nameKey='name'
          innerRadius='52%'
          outerRadius='72%'
          paddingAngle={2}
          stroke='var(--background)'
          strokeWidth={2}
          onClick={(_entry, index) => onSelect(data[index]?.severity ?? 'info')}
        >
          {data.map((item) => (
            <Cell
              key={item.severity}
              fill={SEVERITY_COLORS[item.severity]}
              className='cursor-pointer'
            />
          ))}
        </Pie>
        <Tooltip content={<ChartTooltip />} />
        <Legend
          iconType='circle'
          iconSize={8}
          wrapperStyle={{ fontSize: 12 }}
        />
      </PieChart>
    </ResponsiveContainer>
  )
})
