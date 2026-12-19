import {
  foldedText,
  gridCenter,
  numberTargets,
  type MirrorNode,
  type MirrorRole,
  type MirrorWindow,
  type NumberedTarget,
  type TapTarget,
} from "@popcan/ui"
import type { Size } from "./device-stream"

const TAPPABLE = new Set<MirrorRole>(["button", "link", "checkbox", "switch", "radio", "slider", "textbox", "tab"])

export const GRID_SIZES = [3, 6, 9] as const
export const GRID_DEPTH = 3

export interface Grid {
  rows: number
  path: number[]
}

/** What a voice command can tap on the mirrored screen, numbered the way the overlay shows it; the keyboard is left out. */
export function voiceTargets(windows: readonly MirrorWindow[]): NumberedTarget[] {
  const out: TapTarget[] = []
  const walk = (nodes: readonly MirrorNode[]) => {
    for (const n of nodes) {
      const b = n.bounds
      if (TAPPABLE.has(n.role) && b && !n.disabled && b[2] > b[0] && b[3] > b[1])
        out.push({ id: n.id, name: foldedText(n), bounds: b })
      walk(n.children ?? [])
    }
  }
  for (const w of windows) if (w.kind !== "keyboard") walk(w.nodes)
  return numberTargets(out)
}

/** The next grid size up or down, or the same one at either end. */
export function resized(rows: number, more: boolean): number {
  const at = GRID_SIZES.findIndex((n) => n === rows)
  const next = GRID_SIZES[Math.min(GRID_SIZES.length - 1, Math.max(0, (at < 0 ? 0 : at) + (more ? 1 : -1)))]
  return next ?? GRID_SIZES[0]
}

/** Whether a square number exists in a grid of this size. */
export function hasCell(rows: number, cell: number): boolean {
  return Number.isInteger(cell) && cell >= 1 && cell <= rows * rows
}

/** The phone pixel at the middle of the squares the path picks. */
export function gridPoint(path: readonly number[], rows: number, size: Size): { x: number; y: number } {
  const c = gridCenter(path, rows, rows)
  return {
    x: Math.min(size.width - 1, Math.max(0, Math.round(c.x * size.width))),
    y: Math.min(size.height - 1, Math.max(0, Math.round(c.y * size.height))),
  }
}
