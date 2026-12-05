export type ModuleMatrix = readonly (readonly boolean[])[]

export const maxMatrixSize = 177
export const maxBars = 1024
export const maxBarWidth = 8

export interface MatrixShape {
  size: number
  d: string
  dark: number
}

export function matrixPath(modules: ModuleMatrix, cap = maxMatrixSize): MatrixShape {
  const limit = Math.max(0, Math.min(maxMatrixSize, Math.floor(Number.isFinite(cap) ? cap : maxMatrixSize)))
  const rows = modules.slice(0, limit)
  let size = rows.length
  for (const row of rows) size = Math.max(size, Math.min(limit, row.length))
  let d = ""
  let dark = 0
  rows.forEach((row, y) => {
    let x = 0
    const width = Math.min(limit, row.length)
    while (x < width) {
      if (row[x] !== true) {
        x += 1
        continue
      }
      let run = 0
      while (x + run < width && row[x + run] === true) run += 1
      d += `M${x} ${y}h${run}v1h-${run}z`
      dark += run
      x += run
    }
  })
  return { size, d, dark }
}

export interface BarcodeShape {
  width: number
  d: string
  bars: number
}

function barWidth(value: number): number {
  return Number.isFinite(value) && value > 0 ? Math.min(maxBarWidth, value) : 0
}

export function barcodePath(widths: readonly number[], cap = maxBars): BarcodeShape {
  const limit = Math.max(0, Math.min(maxBars, Math.floor(Number.isFinite(cap) ? cap : maxBars)))
  let x = 0
  let d = ""
  let bars = 0
  widths.slice(0, limit).forEach((raw, index) => {
    const w = barWidth(raw)
    if (index % 2 === 0 && w > 0) {
      d += `M${x} 0h${w}v1h-${w}z`
      bars += 1
    }
    x += w
  })
  return { width: x, d, bars }
}
