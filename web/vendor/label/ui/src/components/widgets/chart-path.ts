export interface ChartBox {
  width: number
  height: number
  inset?: number
}

export interface ChartPoint {
  x: number
  y: number
}

export interface BarRect {
  x: number
  y: number
  width: number
  height: number
}

export const maxChartPoints = 240

export function fmt(value: number): string {
  if (!Number.isFinite(value)) return "0"
  const rounded = Math.round(value * 100) / 100
  return Object.is(rounded, -0) ? "0" : String(rounded)
}

function safeSize(value: number, fallback: number): number {
  return Number.isFinite(value) && value > 0 ? Math.min(value, 100_000) : fallback
}

export function cleanSeries(values: readonly number[], max = maxChartPoints): number[] {
  const cap = Math.max(1, Math.floor(Number.isFinite(max) ? max : maxChartPoints))
  const finite = values.filter((value) => typeof value === "number" && Number.isFinite(value))
  if (finite.length <= cap) return finite
  if (cap === 1) return [finite.at(-1) ?? 0]
  const out: number[] = []
  for (let i = 0; i < cap; i += 1) {
    out.push(finite[Math.round((i * (finite.length - 1)) / (cap - 1))] ?? 0)
  }
  return out
}

export function extent(values: readonly number[]): [number, number] {
  let min = Infinity
  let max = -Infinity
  for (const value of values) {
    if (value < min) min = value
    if (value > max) max = value
  }
  return min === Infinity ? [0, 0] : [min, max]
}

function unit(value: number, min: number, max: number): number {
  const span = max / 2 - min / 2
  if (!(span > 0)) return 0.5
  return Math.min(1, Math.max(0, (value / 2 - min / 2) / span))
}

export function linePoints(values: readonly number[], box: ChartBox): ChartPoint[] {
  const series = cleanSeries(values)
  const width = safeSize(box.width, 100)
  const height = safeSize(box.height, 40)
  const inset = Math.min(height / 2, Math.max(0, Number.isFinite(box.inset) ? (box.inset ?? 0) : 0))
  const [min, max] = extent(series)
  const usable = height - inset * 2
  return series.map((value, index) => ({
    x: series.length === 1 ? width / 2 : (index / (series.length - 1)) * width,
    y: inset + (1 - unit(value, min, max)) * usable,
  }))
}

export function linePath(points: readonly ChartPoint[]): string {
  if (points.length === 0) return ""
  if (points.length === 1) {
    const only = points[0] ?? { x: 0, y: 0 }
    return `M${fmt(only.x - 1)} ${fmt(only.y)}L${fmt(only.x + 1)} ${fmt(only.y)}`
  }
  return points.map((point, index) => `${index === 0 ? "M" : "L"}${fmt(point.x)} ${fmt(point.y)}`).join("")
}

export function areaPath(points: readonly ChartPoint[], height: number): string {
  if (points.length < 2) return ""
  const first = points[0] ?? { x: 0, y: 0 }
  const last = points.at(-1) ?? first
  const base = fmt(safeSize(height, 40))
  return `${linePath(points)}L${fmt(last.x)} ${base}L${fmt(first.x)} ${base}Z`
}

export interface BarBox extends ChartBox {
  gap?: number
  minHeight?: number
}

export function barRects(values: readonly number[], box: BarBox): BarRect[] {
  const series = cleanSeries(values)
  if (series.length === 0) return []
  const width = safeSize(box.width, 100)
  const height = safeSize(box.height, 40)
  const gapInput = box.gap ?? 0
  const gap = Number.isFinite(gapInput) ? Math.max(0, gapInput) : 0
  const minInput = box.minHeight ?? 0
  const minHeight = Number.isFinite(minInput) ? Math.min(height, Math.max(0, minInput)) : 0
  const totalGap = Math.min(width * 0.6, gap * (series.length - 1))
  const barWidth = (width - totalGap) / series.length
  const step = series.length > 1 ? totalGap / (series.length - 1) : 0
  const top = Math.max(0, extent(series)[1])
  return series.map((value, index) => {
    const ratio = top > 0 && value > 0 ? Math.min(1, value / 2 / (top / 2)) : 0
    const barHeight = Math.max(minHeight, ratio * height)
    return { x: index * (barWidth + step), y: height - barHeight, width: barWidth, height: barHeight }
  })
}

export function ringDash(ratio: number, radius: number): { length: number; filled: number } {
  const r = safeSize(radius, 1)
  const length = 2 * Math.PI * r
  const clamped = Number.isFinite(ratio) ? Math.min(1, Math.max(0, ratio)) : 0
  return { length, filled: length * clamped }
}

export const maxStackedBars = 96
export const maxStackedSeries = 8

export interface StackedColumns {
  totals: number[]
  heights: number[][]
}

function stackValue(value: number | undefined): number {
  return value !== undefined && Number.isFinite(value) && value > 0 ? Math.min(value, 1e15) : 0
}

export function stackedColumns(
  series: readonly (readonly number[])[],
  maxBars = maxStackedBars,
  maxSeries = maxStackedSeries,
): StackedColumns {
  const capBars = Math.max(0, Math.trunc(Number.isFinite(maxBars) ? Math.min(maxBars, maxStackedBars) : 0))
  const capSeries = Math.max(0, Math.trunc(Number.isFinite(maxSeries) ? Math.min(maxSeries, maxStackedSeries) : 0))
  const kept = series.slice(0, capSeries)
  const count = Math.min(
    capBars,
    kept.reduce((most, values) => Math.max(most, values.length), 0),
  )
  const columns = Array.from({ length: count }, (_, bar) => kept.map((values) => stackValue(values[bar])))
  const totals = columns.map((parts) => parts.reduce((sum, part) => sum + part, 0))
  const top = totals.reduce((most, total) => Math.max(most, total), 0)
  const heights = columns.map((parts) => parts.map((part) => (top > 0 ? Number(fmt((part / top) * 100)) : 0)))
  return { totals, heights }
}
