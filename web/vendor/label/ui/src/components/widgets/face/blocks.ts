import type { FaceContext, FaceValue } from "./context"
import { cells, clamp, figureNodes } from "./figures"
import {
  box,
  circle,
  draw,
  icon,
  move,
  named,
  rect,
  tap,
  text,
  widthOf,
  type FaceInks,
  type FaceNode,
  type FaceRole,
  type FaceTapTarget,
} from "./nodes"
import type { FaceItemDef, WidgetFaceBlock, WidgetRevealBlock, WidgetTimerBlock } from "./schema"
import { countLines, faceType, measure } from "./text"
import { remaining } from "./values"

export interface BlockFrame {
  w: number
  h: number
  small: boolean
  untitled?: boolean
}

export interface Line {
  key: string
  h: number
  draw: (w: number) => FaceNode[]
}

/** Rows in a frame: all of them, or a scroll area, or pages when the host cannot scroll. */
export function listNodes(
  lines: readonly Line[],
  w: number,
  h: number,
  key: string,
  label: string,
  k: FaceInks,
  c: FaceContext,
): FaceNode[] {
  const total = lines.reduce((sum, l) => sum + l.h, 0)
  const place = (list: readonly Line[], room: number) => {
    let y = 0
    return list.flatMap((l) => {
      const nodes = move(l.draw(room), 0, y)
      y += l.h
      return nodes
    })
  }
  if (total <= h + 0.5) return place(lines, w)
  const row = Math.max(...lines.map((l) => l.h))
  if (!c.paged) return [{ kind: "scroll", x: 0, y: 0, w, h, label, inner: total, nodes: place(lines, w) }]
  const beside = h < row + c.tap
  const size = Math.max(1, Math.floor((beside ? h : h - c.tap) / row))
  const pages = Math.ceil(lines.length / size)
  const at = clamp(c.pages[key] ?? 0, 0, pages - 1)
  const shown = lines.slice(at * size, at * size + size)
  const next = (at + 1) % pages
  if (beside) {
    const room = w - c.tap - 4
    const y = (h - c.tap) / 2
    return [
      ...place(shown, room),
      box(w - c.tap + (c.tap - 32) / 2, y + (c.tap - 32) / 2, 32, 32, 16, k.mid),
      icon("arrow-right", w - c.tap + (c.tap - 16) / 2, y + (c.tap - 16) / 2, 16, k.ink),
      tap(w - c.tap, y, c.tap, c.tap, c.labels.next(at + 1, pages), { kind: "page", key, to: next }, { r: c.tap / 2 }),
    ]
  }
  const y = h - c.tap
  const arrow = (x: number, name: "arrow-left" | "arrow-right", to: number, title: string) => [
    box(x + (c.tap - 32) / 2, y + (c.tap - 32) / 2, 32, 32, 16, k.mid),
    icon(name, x + (c.tap - 16) / 2, y + (c.tap - 16) / 2, 16, k.ink),
    tap(x, y, c.tap, c.tap, title, { kind: "page", key, to }, { r: c.tap / 2 }),
  ]
  return [
    ...place(shown, w),
    ...arrow(-6, "arrow-left", (at + pages - 1) % pages, c.labels.previous(at + 1, pages)),
    text(c.labels.page(at + 1, pages), "small", k.soft, c.tap, y + (c.tap - 17) / 2, w - c.tap * 2, {
      align: "center",
    }),
    ...arrow(w - c.tap + 6, "arrow-right", next, c.labels.next(at + 1, pages)),
  ]
}

export function pill(
  c: FaceContext,
  x: number,
  y: number,
  w: number,
  label: string,
  target: FaceTapTarget,
  colors: { fill: FaceRole; ink: FaceRole },
  more: { icon?: Parameters<typeof icon>[0]; name?: string; disabled?: boolean; pressed?: boolean } = {},
): FaceNode[] {
  const pad = (c.tap - c.pill) / 2
  const out: FaceNode[] = [box(x, y + pad, w, c.pill, c.pill / 2, colors.fill)]
  const words = Math.ceil(measure(label, faceType.row)) + 2
  const withIcon = more.icon !== undefined && (label === "" || words + 24 + 20 <= w)
  const room = Math.max(1, w - 20 - (withIcon && label ? 24 : 0))
  const shown = Math.min(words, room)
  const left = x + (w - shown - (withIcon && label ? 24 : 0)) / 2
  if (withIcon && more.icon)
    out.push(icon(more.icon, label ? left : x + (w - 18) / 2, y + (c.tap - 18) / 2, 18, colors.ink))
  if (label)
    out.push(
      text(label, "row", colors.ink, left + (withIcon ? 24 : 0), y + (c.tap - 20) / 2, shown, { ground: colors.fill }),
    )
  const { name = label, disabled, pressed } = more
  out.push(
    tap(x, y, w, c.tap, name, target, {
      r: c.pill / 2,
      ...(disabled === undefined ? {} : { disabled }),
      ...(pressed === undefined ? {} : { pressed }),
    }),
  )
  return out
}

const titled = (block: WidgetFaceBlock, frame: BlockFrame, c: FaceContext) =>
  !frame.small &&
  !frame.untitled &&
  block.type !== "timer" &&
  "label" in block &&
  block.label !== undefined &&
  block.label !== c.title
    ? 26
    : 0

const optionColumns = (labels: readonly string[], w: number) => {
  const widest = Math.max(...labels.map((l) => widthOf(l, "row"))) + 40
  return widest * 2 + 8 <= w ? 2 : 1
}

/** What a block needs, from the count of its parts only: a tap never changes the frame. */
export function blockHeight(block: WidgetFaceBlock, w: number, c: FaceContext): { min: number; want: number } {
  const t = titled(block, { w, h: 0, small: false }, c)
  switch (block.type) {
    case "scroll": {
      const row = block.items.some((i) => i.image || i.detail) ? 52 : c.tap
      const n = Math.max(1, block.items.length)
      return { min: t + Math.min(n, 2) * row, want: t + Math.min(n, 4) * row + (c.paged && n > 4 ? c.tap : 0) }
    }
    case "check": {
      const n = Math.max(1, block.items.length)
      return { min: t + Math.min(n, 2) * c.tap, want: t + Math.min(n, 5) * c.tap + (c.paged && n > 5 ? c.tap : 0) }
    }
    case "counter":
      return { min: t + c.tap, want: t + c.tap + (block.goal ? 14 : 0) }
    case "choice": {
      const rows = Math.ceil(
        block.options.length /
          optionColumns(
            block.options.map((o) => o.label),
            w,
          ),
      )
      return { min: t + Math.min(rows, 2) * c.tap, want: t + rows * c.tap }
    }
    case "prompt":
      return { min: t + c.tap + 20, want: t + c.tap + 20 }
    case "reveal":
      return { min: t + c.tap, want: t + c.tap }
    case "timer":
      return { min: 52, want: block.total ? 76 : 60 }
    case "steps":
      return { min: t + 46, want: t + 70 }
    case "heatmap": {
      const rows = block.grid.length
      const columns = block.grid[0]?.length ?? 1
      const pitch = Math.min(36, (w - (block.rows ? 64 : 0)) / columns)
      return { min: t + Math.min(rows * 10, 60), want: t + rows * pitch + (block.columns ? 20 : 0) }
    }
    default:
      return { min: t + 26 + 36, want: t + 34 + block.parts.length * 36 }
  }
}

const tick = (done: boolean, k: FaceInks, x: number, y: number): FaceNode[] =>
  done
    ? [box(x, y, 22, 22, 11, k.pill), icon("check", x + 4, y + 4, 14, k.on)]
    : [draw(x, y, 22, 22, [{ d: circle(11, 11, 10), stroke: k.soft, width: 2 }])]

function itemLine(item: FaceItemDef, path: string, row: number, small: boolean, k: FaceInks): Line {
  return {
    key: item.id,
    h: row,
    draw: (w) => {
      const out: FaceNode[] = []
      const lead = item.image ? 51 : 0
      if (item.image)
        out.push({
          kind: "image",
          x: 0,
          y: (row - 40) / 2,
          w: 40,
          h: 40,
          r: 11,
          src: item.image,
          alt: "",
          fx: 50,
          fy: 50,
          zoom: 1,
        })
      const vw = item.value ? Math.min(widthOf(item.value, "row"), (w - lead) * 0.46) : 0
      const tw = w - lead - vw - (vw ? 10 : 0)
      if (small) {
        const lines = Math.min(2, countLines(item.title, faceType.strong, tw))
        out.push(text(item.title, "strong", k.ink, lead, (row - lines * 17) / 2, tw, { lines }))
      } else if (item.detail) {
        out.push(
          text(item.title, "row", k.ink, lead, row / 2 - 19, tw),
          text(item.detail, "small", k.soft, lead, row / 2 + 1, tw),
        )
      } else out.push(text(item.title, "label", k.ink, lead, row / 2 - 10, tw))
      if (item.value) out.push(text(item.value, "row", k.ink, w - vw, row / 2 - 10, vw, { align: "end" }))
      if (item.action)
        out.push(
          tap(0, 0, w, row, item.title, {
            kind: "action",
            action: item.action,
            path,
            value: { kind: "item", id: item.id },
          }),
        )
      return out
    },
  }
}

const emptyNodes = (label: string, w: number, h: number, k: FaceInks): FaceNode[] => [
  text(label, "label", k.soft, 0, Math.max(0, (Math.max(h, 20) - 20) / 2), w, { align: "center" }),
]

const two = (v: number) => String(v).padStart(2, "0")

function timerParts(block: WidgetTimerBlock, c: FaceContext): { value: string; part?: number } {
  const left = remaining(block, c.now)
  if (left === undefined) return { value: c.labels.noTime }
  if (block.ends !== undefined && left <= 0) return { value: block.done ?? c.labels.timeUp, part: 1 }
  const s = Math.abs(left)
  const [days, hours, minutes] = [Math.floor(s / 86400), Math.floor(s / 3600) % 24, Math.floor(s / 60) % 60]
  const value =
    days > 0
      ? c.labels.days(days, hours)
      : hours > 0
        ? `${hours}:${two(minutes)}:${two(s % 60)}`
        : `${minutes}:${two(s % 60)}`
  const done = block.ends === undefined ? s : (block.total ?? 0) - s
  return block.total ? { value, part: clamp(done / block.total, 0, 1) } : { value }
}

export const revealLabel = (block: WidgetRevealBlock, state: FaceValue | undefined, c: FaceContext) =>
  state?.failed ? c.labels.revealFailed : state?.opening ? c.labels.opening : block.button

const amount = (v: number) => String(Math.round(v * 1000) / 1000)

export function blockNodes(
  block: WidgetFaceBlock,
  path: string,
  frame: BlockFrame,
  k: FaceInks,
  c: FaceContext,
): FaceNode[] {
  const { w, small } = frame
  const t = titled(block, frame, c)
  const h = frame.h - t
  const state = c.values[path] ?? {}
  const body = ((): FaceNode[] => {
    switch (block.type) {
      case "scroll": {
        if (block.items.length === 0) return emptyNodes(block.empty ?? c.labels.empty, w, h, k)
        const row = !small && block.items.some((i) => i.image || i.detail) ? 52 : c.tap
        return listNodes(
          block.items.map((item) => itemLine(item, path, row, small, k)),
          w,
          h,
          path,
          block.label ?? c.title,
          k,
          c,
        )
      }
      case "check": {
        if (block.items.length === 0) return emptyNodes(block.empty ?? c.labels.empty, w, h, k)
        const lines = block.items.map((item): Line => ({
          key: item.id,
          h: c.tap,
          draw: (room) => {
            const done = state.done?.[item.id] ?? item.done ?? false
            const detail = item.detail && !small ? item.detail : undefined
            return [
              ...tick(done, k, 0, (c.tap - 22) / 2),
              text(item.title, "label", done ? k.soft : k.ink, 32, c.tap / 2 - (detail ? 19 : 10), room - 32),
              ...(detail ? [text(detail, "small", k.soft, 32, c.tap / 2 + 1, room - 32)] : []),
              tap(
                0,
                0,
                room,
                c.tap,
                item.title,
                {
                  kind: "action",
                  action: block.action ?? "",
                  path,
                  value: { kind: "check", id: item.id, done: !done },
                },
                { checked: done },
              ),
            ]
          },
        }))
        return listNodes(lines, w, h, path, block.label ?? c.title, k, c)
      }
      case "counter": {
        const value = state.count ?? block.value
        const step = block.step ?? 1
        const undo = state.last ?? block.undo ?? 0
        const number = `${amount(value)}${block.goal ? ` / ${amount(block.goal)}` : ""}${block.unit && !small ? ` ${block.unit}` : ""}`
        const side = c.tap
        const add = small ? c.tap + 8 : Math.max(c.tap + 8, Math.min(120, w * 0.34))
        const room = w - side - add - 12
        const kind = (["big", "title", "row"] as const).find((x) => widthOf(number, x) <= room) ?? "row"
        const line = faceType[kind].line
        const act = (delta: number, back?: boolean): FaceTapTarget => ({
          kind: "action",
          action: block.action ?? "",
          path,
          value: { kind: "count", delta, ...(back ? { undo: true } : {}) },
        })
        const off = undo === 0
        if (small) {
          const back = c.tap + 4
          const numeral = widthOf(number, "big") <= w ? "big" : "title"
          return [
            text(number, numeral, k.ink, 0, h - c.tap - faceType[numeral].line - 1, w, { tabular: true }),
            ...pill(
              c,
              0,
              h - c.tap,
              back,
              "",
              act(-undo, true),
              { fill: k.mid, ink: off ? k.soft : k.ink },
              {
                icon: "arrow-u-up-left",
                name: c.labels.undo,
                disabled: off,
              },
            ),
            ...pill(
              c,
              back + 6,
              h - c.tap,
              w - back - 6,
              step === 1 ? "" : `+${amount(step)}`,
              act(step),
              { fill: k.pill, ink: k.on },
              {
                ...(step === 1 ? { icon: "plus" as const } : {}),
                name: c.labels.add(amount(step), block.label),
              },
            ),
          ]
        }
        const out: FaceNode[] = [
          text(number, kind, k.ink, 0, (c.tap - line) / 2, room, { tabular: true }),
          ...pill(
            c,
            w - side - add - 6,
            0,
            side,
            "",
            act(-undo, true),
            { fill: k.mid, ink: off ? k.soft : k.ink },
            {
              icon: "arrow-u-up-left",
              name: c.labels.undo,
              disabled: off,
            },
          ),
          ...pill(
            c,
            w - add,
            0,
            add,
            step === 1 ? "" : `+${amount(step)}`,
            act(step),
            { fill: k.pill, ink: k.on },
            {
              ...(step === 1 ? { icon: "plus" as const } : {}),
              name: c.labels.add(amount(step), block.label),
            },
          ),
        ]
        if (block.goal && h >= c.tap + 12)
          out.push(
            draw(0, c.tap + 4, w, 8, [
              { d: rect(0, 0, w, 8, 4), fill: k.mid },
              { d: rect(0, 0, Math.max(value > 0 ? 8 : 0, w * clamp(value / block.goal, 0, 1)), 8, 4), fill: k.accent },
            ]),
          )
        return out
      }
      case "choice": {
        const chosen = state.chosen ?? block.chosen
        const columns = small
          ? 1
          : optionColumns(
              block.options.map((o) => o.label),
              w,
            )
        const rows = Array.from({ length: Math.ceil(block.options.length / columns) }, (_, i) =>
          block.options.slice(i * columns, i * columns + columns),
        )
        const lines = rows.map((options, i): Line => ({
          key: String(i),
          h: c.tap,
          draw: (room) => {
            const width = (room - (columns - 1) * 8) / columns
            return options.flatMap((option, j) => {
              const on = option.id === chosen
              return pill(
                c,
                j * (width + 8),
                0,
                width,
                option.label,
                { kind: "action", action: block.action ?? "", path, value: { kind: "choice", id: option.id } },
                on ? { fill: k.pill, ink: k.on } : { fill: k.mid, ink: k.ink },
                { pressed: on, ...(on ? { icon: "check" as const } : {}) },
              )
            })
          },
        }))
        return listNodes(lines, w, h, path, block.label, k, c)
      }
      case "prompt": {
        const to = block.via ? c.labels.goesVia(block.to, block.via) : c.labels.goesTo(block.to)
        const who = block.via && measure(to, faceType.small) > w ? c.labels.goesTo(block.via) : to
        if (state.sent && !c.open.has(path))
          return [
            box(0, (c.tap - c.pill) / 2, w, c.pill, c.pill / 2, k.mid),
            icon("check", 14, (c.tap - 16) / 2, 16, k.ink),
            text(c.labels.sent, "row", k.ink, 36, (c.tap - 20) / 2, w - 70, { ground: k.mid }),
            icon("note-pencil", w - 30, (c.tap - 16) / 2, 16, k.ink),
            tap(0, 0, w, c.tap, block.label, { kind: "open", key: path }, { r: c.pill / 2 }),
            text(who, "small", k.soft, 0, c.tap + 2, w),
          ]
        const words = widthOf(block.button, "row") + 24
        const wide = !small && words <= w * 0.42
        const send = wide ? words : c.pill
        const pad = (c.tap - c.pill) / 2
        return [
          box(0, pad, w, c.pill, c.pill / 2, k.mid),
          box(w - send, pad, send, c.pill, c.pill / 2, k.pill),
          ...(wide
            ? [
                text(block.button, "row", k.on, w - send + 12, (c.tap - 20) / 2, send - 24, {
                  align: "center",
                  ground: k.pill,
                }),
              ]
            : [icon("arrow-up", w - send / 2 - 9, (c.tap - 18) / 2, 18, k.on)]),
          {
            kind: "input",
            x: 0,
            y: 0,
            w,
            h: c.tap,
            label: block.label,
            path,
            action: block.action,
            ink: k.ink,
            maxLength: block.maxLength ?? 500,
            button: block.button,
            to,
            send: { x: w - Math.max(send, c.tap), w: Math.max(send, c.tap), icon: "arrow-up" },
            ...(block.placeholder === undefined ? {} : { placeholder: block.placeholder }),
            ...(state.text === undefined ? {} : { text: state.text }),
          },
          text(who, "small", k.soft, 0, c.tap + 2, w),
        ]
      }
      case "reveal": {
        const open = c.open.has(path)
        if (open && state.secret?.text)
          return [
            box(0, (c.tap - c.pill) / 2, w, c.pill, c.pill / 2, k.mid),
            text(state.secret.text, "row", k.ink, 14, (c.tap - 20) / 2, w - 28, { ground: k.mid, tabular: true }),
            tap(0, 0, w, c.tap, c.labels.hide, { kind: "close", key: path }, { r: c.pill / 2 }),
          ]
        return pill(
          c,
          0,
          0,
          w,
          revealLabel(block, state, c),
          { kind: "open", key: path },
          { fill: k.pill, ink: k.on },
          { icon: block.shape === "code" ? "qr-code" : "eye" },
        )
      }
      case "timer": {
        const { value, part } = timerParts(block, c)
        const kind =
          (["hero", "big", "title", "row"] as const).find(
            (x) => widthOf(value, x) <= w && faceType[x].line + (small ? 12 : 20) <= h,
          ) ?? "row"
        const type = faceType[kind]
        const top = small ? 0 : 20
        return [
          ...(small ? [] : [text(block.label, "label", k.soft, 0, 0, w)]),
          text(value, kind, k.ink, 0, top, w, { tabular: true }),
          ...(part !== undefined && h >= top + type.line + 12
            ? [
                draw(0, top + type.line + 4, w, 8, [
                  { d: rect(0, 0, w, 8, 4), fill: k.mid },
                  { d: rect(0, 0, part > 0 ? Math.max(8, w * part) : 0, 8, 4), fill: k.accent },
                ]),
              ]
            : []),
        ]
      }
      case "steps": {
        const n = block.items.length
        const at = block.at
        const big = Math.min(38, h)
        const s = Math.min(28, (w - big) / Math.max(1, n - 1) - 4)
        const now = block.items[Math.min(at, n - 1)]
        const words = h >= big + 22
        const out: FaceNode[] = []
        if (s >= 16) {
          out.push(draw(6, big / 2 - 1.5, w - 12, 3, [{ d: rect(0, 0, w - 12, 3, 1.5), fill: k.mid }]))
          const gap = (w - big - s * (n - 1)) / Math.max(1, n - 1)
          let x = 0
          block.items.forEach((step, i) => {
            const past = i < at
            const size = i === Math.min(at, n - 1) ? big : s
            const fill = i === at ? k.pill : past || at >= n ? k.soft : k.mid
            out.push(box(x, (big - size) / 2, size, size, size / 2, fill))
            const name = past || at >= n ? "check" : step.icon
            const ink = i === at ? k.on : past || at >= n ? k.ground : k.ink
            if (name) out.push(icon(name, x + size / 4, big / 2 - size / 4, size / 2, ink))
            x += size + (s * (n - 1) + big + gap * (n - 1) > 0 ? gap : 0)
          })
        } else {
          const u = (w - (n - 1) * 4) / n
          out.push(
            draw(
              0,
              big / 2 - 5,
              w,
              10,
              [
                { d: block.items.map((_, i) => (i > at ? rect(i * (u + 4), 0, u, 10, 5) : "")).join(""), fill: k.mid },
                {
                  d: block.items.map((_, i) => (i <= at ? rect(i * (u + 4), 0, u, 10, 5) : "")).join(""),
                  fill: k.accent,
                },
              ].filter((shape) => shape.d),
            ),
          )
        }
        if (words && now) {
          const place = c.labels.step(Math.min(at + 1, n), n)
          const pw =
            widthOf(now.label, "strong") + widthOf(place, "small") + 8 > w && w < 200 ? 0 : widthOf(place, "small")
          out.push(text(now.label, "strong", k.ink, 0, big + 5, pw ? w - pw - 8 : w))
          if (pw) out.push(text(place, "small", k.soft, w - pw, big + 5, pw, { align: "end" }))
        }
        return out
      }
      case "heatmap": {
        const left =
          block.rows && !small && w > 180
            ? Math.min(92, Math.max(...block.rows.map((r) => widthOf(r, "small"))) + 8)
            : 0
        const foot = block.columns && !small && h > 60 ? 20 : 0
        const grid = cells(block.grid, w - left, h - foot, k, block.label)
        const size = grid[0] ?? { w: 0, h: 0 }
        const pitch = size.h / Math.max(0.8, block.grid.length - 0.2)
        const out = move(grid, left, 0)
        if (left > 0 && pitch >= 15)
          block.rows?.slice(0, block.grid.length).forEach((name, i) => {
            out.push(text(name, "small", k.soft, 0, i * pitch + pitch * 0.4 - 8.5, left - 8))
          })
        if (foot > 0 && block.columns) {
          const each = size.w / Math.max(1, block.columns.length)
          const show = block.columns.every((x) => widthOf(x, "small") <= each)
          if (show)
            block.columns.forEach((name, i) =>
              out.push(text(name, "small", k.soft, left + i * each, size.h + 3, each, { align: "center" })),
            )
        }
        return out
      }
      default: {
        const done = block.parts.filter((p) => p.done).length
        const bar = figureNodes(
          {
            kind: "figure",
            figure: "stack",
            label: block.label,
            parts: block.parts.map((p) => ({ label: p.label, value: p.value, tone: p.done ? "accent" : "mid" })),
          },
          { w, h: 26, full: false },
          k,
        )
        if (small) return [...bar, text(c.labels.settled(done, block.parts.length), "small", k.soft, 0, 30, w)]
        const row = clamp((h - 34) / block.parts.length, 28, 36)
        const lines = block.parts.map((p): Line => ({
          key: p.id,
          h: row,
          draw: (room) => {
            const value = p.text ?? amount(p.value)
            const vw = Math.min(widthOf(value, "row"), room * 0.46)
            return [
              ...(p.done
                ? tick(true, k, 0, row / 2 - 11)
                : [draw(0, row / 2 - 11, 22, 22, [{ d: circle(11, 11, 10), stroke: k.soft, width: 2 }])]),
              text(p.label, "label", p.done ? k.soft : k.ink, 32, row / 2 - 10, room - 42 - vw),
              text(value, "row", k.ink, room - vw, row / 2 - 10, vw, { align: "end" }),
            ]
          },
        }))
        return [...bar, ...move(listNodes(lines, w, h - 34, path, block.label, k, c), 0, 34)]
      }
    }
  })()
  const title = "label" in block && t > 0 && block.label ? [text(block.label, "row", k.ink, 0, 0, w)] : []
  return named([...title, ...move(body, 0, t)], `block:${path}`)
}
