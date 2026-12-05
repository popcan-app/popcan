import { columnWidth, type DataColumn } from "./cells"

export interface WidthLimits {
  min?: number
  max?: number
}

export interface ResizeKeyInput {
  key: string
  shiftKey?: boolean
  rtl?: boolean
}

export const columnWidthLimits = { min: 48, max: 800, step: 8, bigStep: 64 } as const

function bounds(limits: WidthLimits = {}): { min: number; max: number } {
  const min =
    limits.min !== undefined && Number.isFinite(limits.min)
      ? Math.max(16, Math.round(limits.min))
      : columnWidthLimits.min
  const max =
    limits.max !== undefined && Number.isFinite(limits.max)
      ? Math.max(min, Math.round(limits.max))
      : Math.max(min, columnWidthLimits.max)
  return { min, max }
}

export function clampWidth(width: number, limits?: WidthLimits): number {
  const { min, max } = bounds(limits)
  if (!Number.isFinite(width)) return min
  return Math.min(max, Math.max(min, Math.round(width)))
}

export function resolveWidths(
  columns: readonly Pick<DataColumn, "type" | "width">[],
  widths: readonly (number | null | undefined)[] | undefined,
  limits?: WidthLimits,
): number[] {
  return columns.map((column, index) => {
    const chosen = widths?.[index]
    return clampWidth(chosen ?? columnWidth(column), limits)
  })
}

export function resizeByKey(width: number, input: ResizeKeyInput, limits?: WidthLimits): number | null {
  const { min, max } = bounds(limits)
  const step = input.shiftKey ? columnWidthLimits.bigStep : columnWidthLimits.step
  const grow = input.rtl ? "ArrowLeft" : "ArrowRight"
  const shrink = input.rtl ? "ArrowRight" : "ArrowLeft"
  switch (input.key) {
    case grow:
      return clampWidth(width + step, { min, max })
    case shrink:
      return clampWidth(width - step, { min, max })
    case "Home":
      return min
    case "End":
      return max
    default:
      return null
  }
}

export function resizeByDrag(
  startWidth: number,
  startX: number,
  x: number,
  rtl: boolean,
  limits?: WidthLimits,
): number {
  const delta = rtl ? startX - x : x - startX
  return clampWidth(startWidth + delta, limits)
}

export function withWidth(widths: readonly number[], index: number, width: number): number[] {
  return widths.map((current, at) => (at === index ? width : current))
}
