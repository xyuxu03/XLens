import { memo } from 'react'
import {
  Area,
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

type AssetRiskChartProps = {
  data: Api.Dashboard.AssetTrendPoint[]
}

/** 资产 / 风险趋势：新增资产面积 + 新增漏洞折线 */
export const AssetRiskChart = memo(function AssetRiskChart({
  data,
}: AssetRiskChartProps) {
  if (!data.some((point) => point.count || point.vulnerability_count)) {
    return (
      <div className='flex h-[260px] items-center justify-center text-sm text-muted-foreground'>
        暂无新增资产数据
      </div>
    )
  }

  return (
    <ResponsiveContainer width='100%' height={260}>
      <ComposedChart
        data={data}
        margin={{ top: 8, right: 8, left: -12, bottom: 0 }}
      >
        <defs>
          <linearGradient id='assetTrendFill' x1='0' y1='0' x2='0' y2='1'>
            <stop offset='0%' stopColor='var(--info)' stopOpacity={0.28} />
            <stop offset='100%' stopColor='var(--info)' stopOpacity={0} />
          </linearGradient>
        </defs>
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
        <Area
          isAnimationActive={false}
          type='monotone'
          dataKey='count'
          name='新增资产'
          stroke='var(--info)'
          strokeWidth={2}
          fill='url(#assetTrendFill)'
        />
        <Line
          isAnimationActive={false}
          type='monotone'
          dataKey='vulnerability_count'
          name='新增漏洞'
          stroke='var(--destructive)'
          strokeWidth={2}
          dot={false}
        />
      </ComposedChart>
    </ResponsiveContainer>
  )
})
