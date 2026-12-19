import { memo } from 'react'
import {
  Bar,
  BarChart,
  ResponsiveContainer,
  Tooltip,
  XAxis,
  YAxis,
} from 'recharts'
import { ChartTooltip } from './chart-tooltip'

type TechnologyChartProps = {
  data: Api.Dashboard.TechnologyCount[]
  onSelect: () => void
}

/** Web 指纹 TOP 5 横向柱状图；点击下钻到指纹维度 */
export const TechnologyChart = memo(function TechnologyChart({
  data,
  onSelect,
}: TechnologyChartProps) {
  if (!data.length) {
    return (
      <div className='flex h-[220px] items-center justify-center text-sm text-muted-foreground'>
        暂无指纹数据
      </div>
    )
  }

  return (
    <ResponsiveContainer width='100%' height={220}>
      <BarChart
        data={data}
        layout='vertical'
        margin={{ top: 4, right: 12, left: 0, bottom: 4 }}
      >
        <XAxis
          type='number'
          allowDecimals={false}
          tick={{ fontSize: 11, fill: 'var(--muted-foreground)' }}
          axisLine={false}
          tickLine={false}
        />
        <YAxis
          type='category'
          dataKey='name'
          width={104}
          tick={{ fontSize: 11, fill: 'var(--muted-foreground)' }}
          axisLine={false}
          tickLine={false}
        />
        <Tooltip content={<ChartTooltip />} cursor={{ fill: 'var(--muted)' }} />
        <Bar
          isAnimationActive={false}
          dataKey='value'
          name='站点'
          fill='var(--info)'
          radius={[0, 4, 4, 0]}
          maxBarSize={18}
          onClick={onSelect}
          className='cursor-pointer'
        />
      </BarChart>
    </ResponsiveContainer>
  )
})
