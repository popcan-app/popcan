import { widgetArt, widgetArtInks } from "@popcan/tokens/widget-art"
import {
  widgetGlass,
  widgetGlassStyle,
  widgetPaletteFrom,
  widgetPaletteStyle,
  widgetPhotoUnknown,
} from "@popcan/tokens/widgets"
import {
  useLayoutEffect,
  useMemo,
  useRef,
  useState,
  type ComponentProps,
  type CSSProperties,
  type FormEvent,
  type ReactNode,
  type SyntheticEvent,
} from "react"
import { cn } from "../../../lib/utils"
import type { WidgetDefinition } from "../schema"
import {
  facePlatforms,
  sizeOf,
  widgetFaceLabels,
  type FaceContext,
  type FaceLabels,
  type FacePlatform,
  type FaceValues,
} from "./context"
import { layoutFace } from "./engine"
import { faceIconPath } from "./icons"
import { faceInput } from "./input"
import type { FaceInputNode, FaceNode, FaceRole, FaceShape, FaceTapNode, FaceTapTarget, FaceTapValue } from "./nodes"
import { countLines } from "./text"
import { nextFaceValue } from "./values"

const noValues: FaceValues = {}
const noPages: Readonly<Record<string, number>> = {}
const nothingOpen: ReadonlySet<string> = new Set()

const color = (role: FaceRole) => `var(--wf-${role})`

const place = (n: { x: number; y: number; w: number; h: number }): CSSProperties => ({
  insetInlineStart: n.x,
  top: n.y,
  width: n.w,
  height: n.h,
})

const within = (outer: FaceNode, inner: FaceNode) => {
  const [x, y] = [inner.x + inner.w / 2, inner.y + inner.h / 2]
  return x >= outer.x && x <= outer.x + outer.w && y >= outer.y && y <= outer.y + outer.h
}

const hide = (event: SyntheticEvent<HTMLImageElement>) => {
  event.currentTarget.style.visibility = "hidden"
}

interface Handlers {
  tap: (target: FaceTapTarget) => void
  send: (node: FaceInputNode, text: string) => void
}

function Picture({ src, alt, fx, fy, zoom }: { src: string; alt: string; fx: number; fy: number; zoom: number }) {
  return (
    <img
      key={src}
      src={src}
      alt={alt}
      draggable={false}
      referrerPolicy="no-referrer"
      onError={hide}
      className="block size-full max-w-none object-cover"
      style={{
        objectPosition: `${fx}% ${fy}%`,
        filter: "brightness(var(--wf-photo))",
        ...(zoom === 1 ? {} : { transform: `scale(${zoom})`, transformOrigin: `${fx}% ${fy}%` }),
      }}
    />
  )
}

function Prompt({ node, send }: { node: FaceInputNode; send: Handlers["send"] }) {
  const [value, setValue] = useState(node.text ?? "")
  const ready = value.trim() !== ""
  const submit = (event: FormEvent) => {
    event.preventDefault()
    if (!ready) return
    send(node, value.trim())
    setValue("")
  }
  return (
    <form data-slot="widget-face-prompt" className="absolute" style={place(node)} onSubmit={submit}>
      <input
        type="text"
        autoComplete="off"
        aria-label={`${node.label}. ${node.to}`}
        placeholder={node.placeholder ?? node.label}
        maxLength={node.maxLength}
        value={value}
        onChange={(event) => setValue(event.target.value)}
        className="absolute inset-y-0 start-0 min-w-0 rounded-full bg-transparent ps-3.5 pe-2 text-current outline-offset-[-4px] placeholder:text-current placeholder:opacity-100"
        style={{ width: node.send.x, fontSize: 15 }}
      />
      <button
        type="submit"
        aria-label={node.button}
        aria-disabled={!ready}
        className="absolute inset-y-0 rounded-full bg-transparent outline-offset-[-4px] active:bg-current/10"
        style={{ insetInlineStart: node.send.x, width: node.send.w }}
      />
    </form>
  )
}

function Tap({ node, texts, onTap }: { node: FaceTapNode; texts: readonly string[]; onTap: Handlers["tap"] }) {
  const name = [node.label, ...texts.filter((t) => t !== node.label && !node.label.startsWith(t.replace(/…$/, "")))]
  return (
    <button
      type="button"
      data-slot="widget-face-tap"
      aria-label={name.join(", ")}
      aria-disabled={node.disabled || undefined}
      aria-pressed={node.pressed}
      {...(node.checked === undefined ? {} : { role: "checkbox", "aria-checked": node.checked })}
      onClick={() => {
        if (!node.disabled) onTap(node.target)
      }}
      className="absolute bg-transparent outline-offset-[-3px] outline-current transition-colors not-aria-disabled:active:bg-current/10"
      style={{ ...place(node), borderRadius: node.r }}
    />
  )
}

function paths(shapes: readonly FaceShape[]): ReactNode[] {
  const out: ReactNode[] = []
  for (const shape of shapes)
    out.push(
      <path
        key={out.length}
        d={shape.d}
        fill={shape.fill ? color(shape.fill) : "none"}
        stroke={shape.stroke ? color(shape.stroke) : undefined}
        strokeWidth={shape.width}
        strokeDasharray={shape.dash}
        strokeLinecap={shape.stroke ? "round" : undefined}
        strokeLinejoin={shape.stroke ? "round" : undefined}
        opacity={shape.opacity}
      />,
    )
  return out
}

function layers(list: readonly (readonly [number, string])[]): ReactNode[] {
  const out: ReactNode[] = []
  for (const [ink, d] of list) out.push(<path key={out.length} d={d} fill={widgetArtInks[ink]} fillRule="evenodd" />)
  return out
}

function Nodes({ nodes, handlers }: { nodes: readonly FaceNode[]; handlers: Handlers }): ReactNode {
  const taps = nodes.filter((n) => n.kind === "tap")
  return nodes.map((n, i) => {
    const key = `${n.kind}.${n.slot ?? ""}.${i}`
    switch (n.kind) {
      case "text": {
        const clipped = countLines(n.value, n.type, n.w + 1) > n.lines
        return (
          <span
            key={key}
            data-slot={n.slot === "credit" ? "widget-face-credit" : "widget-face-text"}
            dir="auto"
            title={clipped ? n.value : undefined}
            aria-hidden={taps.some((t) => within(t, n)) || undefined}
            className={cn(
              "pointer-events-none absolute overflow-hidden",
              n.lines > 1 ? "line-clamp-(--lines) [overflow-wrap:anywhere]" : "truncate",
              n.tabular && "tabular-nums",
              clipped && "pointer-events-auto",
            )}
            style={
              {
                ...place(n),
                "--lines": n.lines,
                color: color(n.color),
                fontSize: n.type.size,
                lineHeight: `${n.type.line}px`,
                fontWeight: n.type.weight,
                letterSpacing: n.type.track,
                textAlign: n.align,
              } as CSSProperties
            }
          >
            {n.value}
          </span>
        )
      }
      case "box":
        return (
          <span
            key={key}
            data-slot={n.slot === "panel" ? "widget-face-panel" : "widget-face-shape"}
            aria-hidden
            className="pointer-events-none absolute"
            style={{
              ...place(n),
              borderRadius: n.r,
              ...(n.fill ? { background: color(n.fill) } : {}),
              ...(n.border ? { borderWidth: 3, borderStyle: "solid", borderColor: color(n.border) } : {}),
            }}
          />
        )
      case "draw":
        return (
          <svg
            key={key}
            data-slot="widget-face-drawing"
            {...(n.label ? { role: "img", "aria-label": n.label } : { "aria-hidden": true })}
            viewBox={n.grid ? `0 0 ${n.grid} ${n.grid}` : `0 0 ${Math.max(1, n.w)} ${Math.max(1, n.h)}`}
            shapeRendering={n.crisp ? "crispEdges" : undefined}
            className="pointer-events-none absolute block overflow-hidden"
            style={place(n)}
          >
            {paths(n.shapes)}
          </svg>
        )
      case "icon":
        return (
          <svg
            key={key}
            data-slot="widget-face-icon"
            aria-hidden
            viewBox="0 0 256 256"
            className="pointer-events-none absolute block"
            style={{ ...place(n), ...(n.turn ? { transform: `rotate(${n.turn}deg)` } : {}) }}
          >
            <path d={faceIconPath(n.icon)} fill={color(n.color)} />
          </svg>
        )
      case "art": {
        const art = widgetArt[n.art]
        return (
          <svg
            key={key}
            data-slot="widget-face-art"
            aria-hidden
            viewBox={`0 0 ${art.w} ${art.h}`}
            className="pointer-events-none absolute block"
            style={{ ...place(n), filter: "brightness(var(--wf-photo))" }}
          >
            {layers(art.layers)}
          </svg>
        )
      }
      case "image":
        return (
          <span
            key={key}
            data-slot="widget-face-image"
            className="pointer-events-none absolute overflow-hidden"
            style={{ ...place(n), borderRadius: n.r, background: color("mid") }}
          >
            <Picture src={n.src} alt={n.alt} fx={n.fx} fy={n.fy} zoom={n.zoom} />
          </span>
        )
      case "glass":
        return (
          <span
            key={key}
            data-slot="widget-face-glass"
            aria-hidden
            className={cn("pointer-events-none absolute overflow-hidden", !n.behind && "backdrop-blur-md")}
            style={{ ...place(n), borderRadius: n.r }}
          >
            {n.behind && (
              <span className="absolute" style={place({ ...n.behind, x: n.behind.x - n.x, y: n.behind.y - n.y })}>
                <Picture src={n.behind.src} alt="" fx={n.behind.fx} fy={n.behind.fy} zoom={n.behind.zoom} />
              </span>
            )}
            <span
              className="absolute inset-0 inset-ring inset-ring-paper/25"
              style={{ borderRadius: n.r, background: "var(--wf-g-tint)" }}
            />
          </span>
        )
      case "tap":
        return (
          <Tap
            key={key}
            node={n}
            onTap={handlers.tap}
            texts={nodes.flatMap((t) => (t.kind === "text" && n.w < 400 && n.h < 120 && within(n, t) ? [t.value] : []))}
          />
        )
      case "input":
        return (
          <span key={key} style={{ color: color(n.ink) }}>
            <Prompt key={n.text} node={n} send={handlers.send} />
          </span>
        )
      case "scroll":
        return (
          <div
            key={key}
            data-slot="widget-face-scroll"
            role="group"
            aria-label={n.label}
            tabIndex={0}
            className="absolute overflow-x-hidden overflow-y-auto overscroll-contain rounded-md [scrollbar-width:none]"
            style={place(n)}
          >
            <div className="relative" style={{ height: n.inner }}>
              <Nodes nodes={n.nodes} handlers={handlers} />
            </div>
          </div>
        )
      default:
        return null
    }
  })
}

function cardStyle(widget: WidgetDefinition): CSSProperties {
  const { face } = widget
  const own = face?.color ? widgetPaletteFrom(face.color) : undefined
  const photo = face?.picture?.kind === "photo" ? face.picture : undefined
  return {
    ...(own ? widgetPaletteStyle(own) : {}),
    ...(photo
      ? widgetGlassStyle(
          widgetGlass(
            photo.light && photo.dark && photo.average
              ? { light: photo.light, dark: photo.dark, average: photo.average }
              : widgetPhotoUnknown,
          ),
        )
      : {}),
  }
}

export type FaceActionHandler = (action: string, path: string, value?: FaceTapValue) => void

export interface WidgetFaceProps extends Omit<ComponentProps<"article">, "title" | "children"> {
  widget: WidgetDefinition
  size?: NonNullable<WidgetDefinition["size"]>
  platform?: FacePlatform
  /** A fixed size in pixels. Without it the card fills its place and measures it. */
  frame?: readonly [number, number]
  paged?: boolean
  values?: FaceValues
  now?: number
  onAction?: FaceActionHandler
  onReveal?: (path: string) => void
  labels?: Partial<FaceLabels>
  menu?: ReactNode
  menuShown?: boolean
  footer?: ReactNode
}

function WidgetFace({
  widget,
  size = widget.size ?? "s",
  platform = "web",
  frame,
  paged,
  values,
  now,
  onAction,
  onReveal,
  labels,
  menu,
  menuShown = false,
  footer,
  className,
  style,
  ...props
}: WidgetFaceProps) {
  const device = facePlatforms[platform]
  const asked = size === "w" ? "m" : size
  const root = useRef<HTMLElement>(null)
  const [measured, setMeasured] = useState<readonly [number, number]>()
  const [own, setOwn] = useState<{ widget: WidgetDefinition; values: FaceValues }>({ widget, values: noValues })
  const [pages, setPages] = useState(noPages)
  const [open, setOpen] = useState(nothingOpen)
  const [said, setSaid] = useState("")
  const fixed = frame !== undefined

  useLayoutEffect(() => {
    const element = root.current
    if (!element || fixed) return undefined
    const read = () => {
      const { clientWidth, clientHeight } = element
      if (clientWidth < 40 || clientHeight < 40) return
      setMeasured((old) => (old?.[0] === clientWidth && old[1] === clientHeight ? old : [clientWidth, clientHeight]))
    }
    read()
    const observer = new ResizeObserver(read)
    observer.observe(element)
    return () => observer.disconnect()
  }, [fixed])

  const [w, h] = frame ?? measured ?? device[asked]
  const held = values ?? (own.widget === widget ? own.values : noValues)
  const input = useMemo(() => faceInput(widget), [widget])
  const words = useMemo(() => ({ ...widgetFaceLabels, ...labels }), [labels])
  const context: FaceContext = {
    w,
    h,
    size: sizeOf(size, w, h),
    tap: device.tap,
    pill: device.pill,
    paged: paged ?? device.paged,
    title: widget.title,
    labels: words,
    values: held,
    pages,
    open,
    ...(now === undefined ? {} : { now }),
  }
  const nodes = layoutFace(input, context)

  const act = (action: string, path: string, value?: FaceTapValue) => {
    const block = input.blocks.find((b) => b.path === path)
    if (block && value) {
      const next = nextFaceValue(block.def, held[path], value)
      if (!values) setOwn({ widget, values: { ...held, [path]: next } })
      if (value.kind === "count") setSaid(String(next.count ?? ""))
      if (value.kind === "prompt") setSaid(words.sent)
    }
    onAction?.(action, path, value)
  }

  const handlers: Handlers = {
    send: (node, text) => {
      setOpen((old) => new Set([...old].filter((key) => key !== node.path)))
      act(node.action, node.path, { kind: "prompt", text })
    },
    tap: (target) => {
      if (target.kind === "action") act(target.action, target.path, target.value)
      else if (target.kind === "page") setPages((old) => ({ ...old, [target.key]: target.to }))
      else if (target.kind === "close") setOpen((old) => new Set([...old].filter((key) => key !== target.key)))
      else {
        const block = input.blocks.find((b) => b.path === target.key)
        if (block?.def.type === "reveal" && !held[target.key]?.secret) {
          if (!onReveal) return
          onReveal(target.key)
        }
        setOpen((old) => new Set([...old, target.key]))
      }
    },
  }

  return (
    <article
      ref={root}
      data-slot="widget-face"
      data-widget-id={widget.id}
      data-widget-palette={widget.face?.palette ?? "paper"}
      data-size={context.size}
      aria-label={widget.title}
      className={cn(
        "group/widget squircle relative isolate min-h-0 min-w-0 overflow-hidden rounded-widget font-sans",
        !fixed && { s: "", m: "col-span-2", l: "col-span-2 row-span-2", w: "col-span-full" }[size],
        className,
      )}
      style={{
        background: color("base"),
        color: color("ink"),
        ...cardStyle(widget),
        ...(fixed ? { width: w, height: h } : {}),
        ...style,
      }}
      {...props}
    >
      <Nodes nodes={nodes} handlers={handlers} />
      <span role="status" className="sr-only">
        {said}
      </span>
      {menu && (
        <span
          data-slot="widget-face-menu"
          data-shown={menuShown || undefined}
          className="absolute end-2 top-2 z-10 flex opacity-0 transition-opacity group-focus-within/widget:opacity-100 group-hover/widget:opacity-100 data-shown:opacity-100 motion-reduce:transition-none pointer-coarse:opacity-100 [&_button]:bg-glass [&_button]:text-foreground [&_button]:backdrop-blur-sm"
        >
          {menu}
        </span>
      )}
      {footer && (
        <footer
          data-slot="widget-face-footer"
          className="absolute inset-x-2 bottom-2 z-10 rounded-xl bg-card px-2.5 py-1.5 text-xs text-card-foreground empty:hidden"
        >
          {footer}
        </footer>
      )}
    </article>
  )
}

export { WidgetFace }
