export interface Screenshot {
  id: string
  src: string
  alt?: string
  width?: number
  height?: number
}

export function wrapIndex(index: number, count: number): number {
  return count <= 0 ? 0 : ((index % count) + count) % count
}

export function viewerStep(key: string, index: number, count: number, rtl: boolean): number | null {
  if (key === "Home") return 0
  if (key === "End") return Math.max(0, count - 1)
  if (key !== "ArrowLeft" && key !== "ArrowRight") return null
  const forward = (key === "ArrowRight") !== rtl
  return wrapIndex(index + (forward ? 1 : -1), count)
}

const minSwipe = 40

export function swipeStep(dx: number, dy: number, rtl: boolean): -1 | 0 | 1 {
  if (!Number.isFinite(dx) || Math.abs(dx) < minSwipe || Math.abs(dx) < Math.abs(dy) * 1.5) return 0
  return dx < 0 !== rtl ? 1 : -1
}

export function shotRatio({ width, height }: Screenshot): number | undefined {
  if (!width || !height || width <= 0 || height <= 0) return undefined
  const ratio = width / height
  return Number.isFinite(ratio) ? Math.min(3, Math.max(0.3, ratio)) : undefined
}
