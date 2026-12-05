export type PanelEdge = "start" | "end"

export function clampSize(size: number, min: number, max: number): number {
  if (!Number.isFinite(size)) return min
  return Math.min(max, Math.max(min, Math.round(size)))
}

export function resizeBy(
  start: number,
  deltaX: number,
  edge: PanelEdge,
  rtl: boolean,
  min: number,
  max: number,
): number {
  const towardEnd = rtl ? -deltaX : deltaX
  return clampSize(edge === "start" ? start + towardEnd : start - towardEnd, min, max)
}
