/**
 * Namespace Api
 *
 * All backend api type
 */
declare namespace Api {
  namespace Common {
    /** common params of paginating (legacy, used by useTable hook) */
    interface PaginatingCommonParams {
      /** current page number */
      current: number
      /** page size */
      size: number
      /** total count */
      total: number
    }

    /** common params of paginating query list data (legacy, used by useTable hook) */
    interface PaginatingQueryRecord<
      T = unknown,
    > extends PaginatingCommonParams {
      records: T[]
    }

    /** common search params of table (legacy) */
    type CommonSearchParams = Pick<
      Common.PaginatingCommonParams,
      'current' | 'size'
    >

    /**
     * enable status (legacy)
     *
     * - "1": enabled
     * - "2": disabled
     */
    type EnableStatus = '1' | '2'

    /** common record (legacy) */
    type CommonRecord<T = unknown> = {
      id: number
      createBy: string
      createTime: string
      updateBy: string
      updateTime: string
      status: EnableStatus | null
    } & T

    /** XLens: page limit/offset params */
    interface PaginatingParams {
      limit?: number
      offset?: number
    }

    /** XLens: paginated list response (limit/offset style) */
    interface Paginated<T> {
      items: T[]
      total: number
      limit: number
      offset: number
    }

    /** XLens: time range filter (based on Observation since/until) */
    interface TimeRange {
      since?: string
      until?: string
    }
  }
}
