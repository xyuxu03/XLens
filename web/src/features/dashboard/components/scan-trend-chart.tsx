import { memo } from 'react'
import {
  Bar,
  CartesianGrid,
  ComposedChart,
  Legend,
  Line,
  ResponsiveContainer,
  Tooltip,
  XAxis,
  YAxis,
} from 'recharts'
import { shortDay } from '../utils'
import { ChartTooltip } from './chart-tooltip'

type ScanTrendChartProps = {
  data: Api.Dashboard.ScanTrendPoint[]
}

/** 任务趋势：创建（柱）+ 完成/失败（线） */
export const ScanTrendChart = memo(function ScanTrendChart({
  data,
}: ScanTrendChartProps) {
  if (!data.some((point) => point.created || point.completed || point.failed)) {
    return (
      <div className='flex h-[260px] items-center justify-center text-sm text-muted-foreground'>
        暂无任务数据
      </div>
    )
  }

  return (
    <ResponsiveContainer width='100%' height={260}>
      <ComposedChart
        data={data}
        margin={{ top: 8, right: 8, left: -12, bottom: 0 }}
      >
        <CartesianGrid
          strokeDasharray='3 3'
          stroke='var(--border)'
          vertical={false}
        />
        <XAxis
          dataKey='date'
          tickFormatter={shortDay}
          tick={{ fontSize: 11, fill: 'var(--muted-foreground)' }}
          axisLine={false}
          tickLine={false}
        />
        <YAxis
          allowDecimals={false}
          tick={{ fontSize: 11, fill: 'var(--muted-foreground)' }}
          axisLine={false}
          tickLine={false}
        />
        <Tooltip
          content={<ChartTooltip />}
          cursor={{ stroke: 'var(--border)' }}
        />
        <Legend
          iconType='circle'
          iconSize={8}
          wrapperStyle={{ fontSize: 12 }}
        />
        <Bar
          isAnimationActive={false}
          dataKey='created'
          name='创建'
          fill='var(--primary)'
          radius={[3, 3, 0, 0]}
          maxBarSize={18}
        />
        <Line
          isAnimationActive={false}
          type='monotone'
          dataKey='completed'
          name='完成'
          stroke='var(--success)'
          strokeWidth={2}
          dot={false}
        />
        <Line
          type='monotone'
          dataKey='failed'
          name='失败'
          stroke='var(--destructive)'
          strokeWidth={2}
          dot={false}
        />
      </ComposedChart>
    </ResponsiveContainer>
  )
})
