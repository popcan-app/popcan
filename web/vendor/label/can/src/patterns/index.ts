import type { Flavour, PatternId } from "../catalog"
import { seeded } from "../random"
import { arcade } from "./arcade"
import { bloom } from "./bloom"
import { circuit } from "./circuit"
import { citrus } from "./citrus"
import { confetti } from "./confetti"
import { ember } from "./ember"
import { frost } from "./frost"
import { jungle } from "./jungle"
import { midnight } from "./midnight"
import { staticPattern } from "./static"
import { sunset } from "./sunset"
import { tidal } from "./tidal"
import type { Pattern } from "./types"

export type { Pattern } from "./types"

export const PATTERNS: Record<PatternId, Pattern> = {
  ember,
  tidal,
  static: staticPattern,
  bloom,
  citrus,
  arcade,
  frost,
  jungle,
  sunset,
  circuit,
  confetti,
  midnight,
}

export function paintPattern(ctx: CanvasRenderingContext2D, W: number, H: number, flavour: Flavour): void {
  ctx.save()
  ctx.setTransform(1, 0, 0, 1, 0, 0)
  ctx.clearRect(0, 0, W, H)
  try {
    PATTERNS[flavour.id](ctx, W, H, W / (Math.PI * 2), flavour.pal, seeded(flavour.id))
  } catch {
    ctx.fillStyle = flavour.pal.base
    ctx.fillRect(0, 0, W, H)
  }
  ctx.restore()
}
