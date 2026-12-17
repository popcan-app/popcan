import { layoutFace, type FaceInput } from "./engine"
import type { FaceContext, FaceValue } from "./context"
import type { FaceNode, FaceTapNode, FaceTextNode } from "./nodes"
import { countLines, measure } from "./text"

interface Rect {
  x: number
  y: number
  w: number
  h: number
}

const inset = { side: 6, top: 5 }
const meets = (a: Rect, b: Rect, by = 1) =>
  a.x < b.x + b.w - by && b.x < a.x + a.w - by && a.y < b.y + b.h - by && b.y < a.y + a.h - by
const bottom = (r: Rect) => r.y + r.h
const say = (r: Rect) => [r.x, r.y, r.w, r.h].map((v) => Math.round(v)).join(",")

const inked = (t: FaceTextNode): Rect => {
  const w = t.lines > 1 && countLines(t.value, t.type, t.w) > 1 ? t.w : Math.min(t.w, measure(t.value, t.type))
  const x = t.align === "end" ? t.x + t.w - w : t.align === "center" ? t.x + (t.w - w) / 2 : t.x
  return { x, y: t.y, w, h: t.h }
}

function inside(
  nodes: readonly FaceNode[],
  frame: { w: number; h: number; inset: typeof inset },
  c: FaceContext,
  strict: boolean,
): string[] {
  const bad: string[] = []
  const texts = nodes.filter((n) => n.kind === "text")
  const taps = nodes.filter((n) => n.kind === "tap" || n.kind === "input")
  for (const n of nodes) {
    if (![n.x, n.y, n.w, n.h].every(Number.isFinite) || n.w <= 0 || n.h < 0) bad.push(`broken ${n.kind} ${say(n)}`)
    if (n.kind === "draw" && n.shapes.some((s) => /NaN|undefined|Infinity/.test(s.d)))
      bad.push(`broken drawing ${n.label ?? ""}`)
    if (n.kind === "scroll")
      bad.push(...inside(n.nodes, { w: n.w, h: n.inner, inset: { side: -8, top: -1 } }, c, strict))
  }
  texts.forEach((t, i) => {
    const r = inked(t)
    const { side, top } = frame.inset
    if (t.slot !== "credit" && (r.x < side || r.y < top || r.x + r.w > frame.w - side || bottom(r) > frame.h - top))
      bad.push(`edge "${t.value}" ${say(r)} of ${frame.w}x${frame.h}`)
    if (strict && (t.lines === 1 ? measure(t.value, t.type) > t.w + 1 : countLines(t.value, t.type, t.w) > t.lines))
      bad.push(`cut "${t.value}" in ${Math.round(t.w)}`)
    for (const other of texts.slice(0, i))
      if (meets(r, inked(other), 2)) bad.push(`overlap "${other.value}" and "${t.value}"`)
  })
  const drawn = nodes.filter(
    (n) => n.slot === "picture" && (n.kind === "art" || n.kind === "draw" || n.kind === "icon"),
  )
  for (const p of drawn)
    for (const t of texts)
      if ((t.slot === "head" || t.slot === "rows" || t.slot === "panel") && meets(inked(t), p, 5))
        bad.push(`"${t.value}" over the ${p.kind} ${say(p)}`)
  taps.forEach((t, i) => {
    if (t.w < c.tap - 0.5 || t.h < c.tap - 0.5) bad.push(`small target "${t.label}" ${say(t)}`)
    if (t.x < -0.5 || t.y < -0.5 || t.x + t.w > frame.w + 0.5 || bottom(t) > frame.h + 0.5)
      bad.push(`target outside "${t.label}" ${say(t)}`)
    for (const other of taps.slice(0, i))
      if (meets(t, other, 5)) bad.push(`targets overlap "${other.label}" and "${t.label}"`)
    for (const text of texts) {
      const r = inked(text)
      const over = meets(r, t, 4)
      const within = r.x >= t.x - 1 && r.x + r.w <= t.x + t.w + 1 && r.y >= t.y - 2 && bottom(r) <= bottom(t) + 2
      if (over && !within) bad.push(`"${text.value}" runs under "${t.label}"`)
    }
  })
  return bad
}

/** What is wrong with one drawn card: cut, off the edge, overlapping, hard to tap. */
export const problems = (nodes: readonly FaceNode[], c: FaceContext, strict: boolean): string[] =>
  inside(nodes, { w: c.w, h: c.h, inset }, c, strict)

const slots = (nodes: readonly FaceNode[]) => {
  const out = new Map<string, Rect>()
  for (const n of nodes) {
    if (!n.slot || n.kind === "text" || n.kind === "icon" || n.kind === "tap" || n.kind === "input") continue
    const r = out.get(n.slot)
    if (!r) out.set(n.slot, { x: n.x, y: n.y, w: n.x + n.w, h: n.y + n.h })
    else
      out.set(n.slot, {
        x: Math.min(r.x, n.x),
        y: Math.min(r.y, n.y),
        w: Math.max(r.w, n.x + n.w),
        h: Math.max(r.h, n.y + n.h),
      })
  }
  return out
}

const tapsOf = (list: readonly FaceNode[]) => list.filter((n): n is FaceTapNode => n.kind === "tap")

/** Frames that moved between two drawings of the same card. */
export function shifts(before: readonly FaceNode[], after: readonly FaceNode[]): string[] {
  const bad: string[] = []
  const [a, b] = [slots(before), slots(after)]
  for (const [name, r] of a) {
    const next = b.get(name)
    if (next && [r.x - next.x, r.y - next.y].some((v) => Math.abs(v) > 1.5))
      bad.push(`"${name}" moved ${say(r)} to ${say(next)}`)
  }
  for (const t of tapsOf(before)) {
    const next = tapsOf(after).find((n) => n.label === t.label)
    if (next && Math.abs(next.x - t.x) + Math.abs(next.y - t.y) > 1.5) bad.push(`"${t.label}" moved`)
  }
  return bad
}

export function withValue(c: FaceContext, path: string, value: FaceValue): FaceContext {
  return { ...c, values: { ...c.values, [path]: value } }
}

export const relayout = (input: FaceInput, c: FaceContext) => layoutFace(input, c)
