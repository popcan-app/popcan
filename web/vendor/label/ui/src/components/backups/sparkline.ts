export interface SparklineGeometry {
  line: string
  area: string
  last: { x: number; y: number }
  flat: boolean
}

export interface SparklineOptions {
  width?: number
  height?: number
  inset?: number
  maxPoints?: number
}

function round(value: number): string {
  const fixed = (Math.round(value * 10) / 10).toFixed(1)
  return fixed === "-0.0" ? "0.0" : fixed
}

function positive(value: number | undefined, fallback: number): number {
  return value !== undefined && Number.isFinite(value) && value > 0 ? value : fallback
}

export function sparklinePath(values: readonly number[], options: SparklineOptions = {}): SparklineGeometry | null {
  const width = positive(options.width, 120)
  const height = positive(options.height, 32)
  const inset = Math.min(height / 2, Math.max(0, options.inset ?? 3))
  const maxPoints = Math.max(2, Math.floor(positive(options.maxPoints, 240)))
  const points = values.length > maxPoints ? values.slice(-maxPoints) : values

  let min = Number.POSITIVE_INFINITY
  let max = Number.NEGATIVE_INFINITY
  let finite = 0
  for (const value of points) {
    if (!Number.isFinite(value)) continue
    finite += 1
    if (value < min) min = value
    if (value > max) max = value
  }
  if (finite < 2) return null

  const flat = max === min
  const halfRange = max / 2 - min / 2
  const span = height - inset * 2
  const step = width / (points.length - 1)
  const yOf = (value: number) => {
    if (flat) return height / 2
    const ratio = (value / 2 - min / 2) / halfRange
    return height - inset - ratio * span
  }

  const segments: string[] = []
  const runs: { from: number; to: number }[] = []
  let runStart = -1
  let last = { x: 0, y: height / 2 }
  for (const [index, value] of points.entries()) {
    if (!Number.isFinite(value)) {
      if (runStart >= 0) runs.push({ from: runStart, to: index - 1 })
      runStart = -1
      continue
    }
    const x = index * step
    const y = yOf(value)
    segments.push(`${runStart < 0 ? "M" : "L"}${round(x)} ${round(y)}`)
    if (runStart < 0) runStart = index
    last = { x: Number(round(x)), y: Number(round(y)) }
  }
  if (runStart >= 0) runs.push({ from: runStart, to: points.length - 1 })

  const area = runs
    .filter((run) => run.to > run.from)
    .map((run) => {
      const body = points
        .slice(run.from, run.to + 1)
        .map((value, offset) => `L${round((run.from + offset) * step)} ${round(yOf(value))}`)
        .join(" ")
      return `M${round(run.from * step)} ${round(height)} ${body} L${round(run.to * step)} ${round(height)} Z`
    })
    .join(" ")

  return { line: segments.join(" "), area, last, flat }
}
