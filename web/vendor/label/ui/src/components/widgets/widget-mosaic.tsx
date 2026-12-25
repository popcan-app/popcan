import { ArrowLeft, ArrowRight, X } from "lucide-react"
import {
  createContext,
  useCallback,
  useContext,
  useEffect,
  useMemo,
  useRef,
  type ComponentProps,
  type ReactNode,
} from "react"
import { focusIsLost } from "../../lib/keep-focus"
import { cn } from "../../lib/utils"
import { IconButton } from "../button"
import type { WidgetSize } from "./widget-card"

const spans: Record<WidgetSize, string> = {
  s: "",
  m: "@xs/widget-mosaic:col-span-2",
  l: "row-span-2 @xs/widget-mosaic:col-span-2",
  w: "col-span-full",
}

export interface WidgetMosaicLabels {
  earlierLabel: (title: string) => string
  laterLabel: (title: string) => string
  removeLabel: (title: string) => string
  movedLabel: (title: string, at: number, total: number) => string
}

export const widgetMosaicLabels: WidgetMosaicLabels = {
  earlierLabel: (title) => `Move ${title} earlier`,
  laterLabel: (title) => `Move ${title} later`,
  removeLabel: (title) => `Remove ${title}`,
  movedLabel: (title, at, total) => `${title}, ${at} of ${total}`,
}

interface Change {
  item: HTMLElement
  title: string
  at: number
  next: Element | null
}

interface Mosaic {
  arranging: boolean
  labels: WidgetMosaicLabels
  note: (item: HTMLElement, title: string) => void
}

const MosaicContext = createContext<Mosaic>({ arranging: false, labels: widgetMosaicLabels, note: () => {} })

const cardsOf = (list: HTMLElement) => [
  ...list.querySelectorAll(':scope > [data-slot="widget-mosaic-item"][data-title]'),
]

export interface WidgetMosaicProps extends ComponentProps<"ul"> {
  arranging?: boolean
  labels?: Partial<WidgetMosaicLabels>
}

function WidgetMosaic({ arranging = false, labels, className, ...props }: WidgetMosaicProps) {
  const list = useRef<HTMLUListElement>(null)
  const status = useRef<HTMLSpanElement>(null)
  const change = useRef<Change | null>(null)

  const note = useCallback((item: HTMLElement, title: string) => {
    if (!list.current) return
    change.current = {
      item,
      title,
      at: cardsOf(list.current).indexOf(item),
      next: item.nextElementSibling ?? item.previousElementSibling,
    }
  }, [])
  const context = useMemo<Mosaic>(
    () => ({ arranging, labels: { ...widgetMosaicLabels, ...labels }, note }),
    [arranging, labels, note],
  )

  useEffect(() => {
    const made = change.current
    const el = list.current
    if (!made || !el) return
    if (made.item.isConnected) {
      const cards = cardsOf(el)
      const at = cards.indexOf(made.item)
      if (at === made.at) return
      change.current = null
      made.item.scrollIntoView({ block: "nearest" })
      if (status.current) status.current.textContent = context.labels.movedLabel(made.title, at + 1, cards.length)
      return
    }
    change.current = null
    if (!focusIsLost(el.ownerDocument)) return
    const near =
      made.next?.querySelector<HTMLElement>('[data-tool="remove"]') ?? made.next?.querySelector<HTMLElement>("button")
    ;(near ?? el).focus({ preventScroll: near === undefined })
  })

  return (
    <MosaicContext value={context}>
      <div data-slot="widget-mosaic" className="@container/widget-mosaic min-w-0">
        <ul
          ref={list}
          tabIndex={-1}
          data-arranging={arranging || undefined}
          className={cn(
            "grid min-w-0 grid-flow-dense auto-rows-[minmax(7.75rem,auto)] grid-cols-1 gap-3 outline-hidden @xs/widget-mosaic:grid-cols-2 @3xl/widget-mosaic:grid-cols-4",
            className,
          )}
          {...props}
        />
        <span ref={status} role="status" className="sr-only" />
      </div>
    </MosaicContext>
  )
}

export interface WidgetMosaicItemProps extends Omit<ComponentProps<"li">, "title" | "children"> {
  size?: WidgetSize
  /** Names the card in the Arrange state. A tile that is not a widget, such as `AddWidgetTile`, has none. */
  title?: string
  onEarlier?: () => void
  onLater?: () => void
  onRemove?: () => void
  /** More for the Arrange state, such as a menu with the sizes. */
  tools?: ReactNode
  children: ReactNode
}

function WidgetMosaicItem({
  size = "s",
  title,
  onEarlier,
  onLater,
  onRemove,
  tools,
  className,
  children,
  ...props
}: WidgetMosaicItemProps) {
  const { arranging, labels, note } = useContext(MosaicContext)
  const item = useRef<HTMLLIElement>(null)
  const shown = arranging && title !== undefined
  const movable = Boolean(onEarlier || onLater)
  const run = (action: (() => void) | undefined) => () => {
    if (!action || !item.current || title === undefined) return
    note(item.current, title)
    action()
  }
  return (
    <li
      ref={item}
      data-slot="widget-mosaic-item"
      data-size={size}
      data-title={title}
      className={cn("relative flex min-w-0", spans[size], className)}
      {...props}
    >
      <div
        data-slot="widget-mosaic-card"
        inert={shown}
        className="flex min-w-0 flex-1 *:min-w-0 *:flex-1 *:rounded-widget"
      >
        {children}
      </div>
      {shown && (
        <div
          role="group"
          aria-label={title}
          data-slot="widget-mosaic-tools"
          className="absolute end-2 top-2 z-10 flex max-w-[calc(100%-1rem)] items-center gap-0.5 rounded-full bg-surface p-0.5 text-foreground shadow-raise [&_[data-slot=icon-button-label]]:hidden! [&_button]:rounded-full large:[&_button]:px-0"
        >
          {movable && (
            <>
              <IconButton
                label={labels.earlierLabel(title)}
                size="sm"
                aria-disabled={onEarlier === undefined || undefined}
                onClick={run(onEarlier)}
              >
                <ArrowLeft aria-hidden className="rtl:-scale-x-100" />
              </IconButton>
              <IconButton
                label={labels.laterLabel(title)}
                size="sm"
                aria-disabled={onLater === undefined || undefined}
                onClick={run(onLater)}
              >
                <ArrowRight aria-hidden className="rtl:-scale-x-100" />
              </IconButton>
            </>
          )}
          {tools}
          {onRemove && (
            <IconButton data-tool="remove" label={labels.removeLabel(title)} size="sm" onClick={run(onRemove)}>
              <X aria-hidden />
            </IconButton>
          )}
        </div>
      )}
    </li>
  )
}

export { WidgetMosaic, WidgetMosaicItem }
