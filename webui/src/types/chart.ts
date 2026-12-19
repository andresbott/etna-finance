/**
 * What ECharts passes per series to the formatter of a tooltip with `trigger: 'axis'`: the fields the charts read.
 * Written by hand, so the compiler can't check it against ECharts, whose own CallbackDataParams lacks axisValue.
 */
export interface AxisTooltipParam {
    axisValue?: string
    name?: string
    seriesName?: string
    seriesType?: string
    marker?: string
    /** The point: a number, an object with a value, or null for a gap. Read a candlestick from `data` instead. */
    value?: number | { value?: number | null } | null
    data?: unknown
}
