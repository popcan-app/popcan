import type { Palette } from "../catalog"
import type { Random } from "../random"

export type Pattern = (
  ctx: CanvasRenderingContext2D,
  W: number,
  H: number,
  k: number,
  pal: Palette,
  rnd: Random,
) => void
