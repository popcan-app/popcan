import { Button, Callout, MarkdownView, Panel, Tag, WidgetView } from "@popcan/ui"
import { useEffect, useEffectEvent, useMemo, useState, type ReactNode } from "react"
import type { PageAnswer, PageBlock, PageItem } from "../api/api.gen"
import { t } from "../i18n"
import { widgetProps } from "../i18n/kit-widgets.gen"
import { clock } from "../lib/format"
import { blockLabels } from "../lib/widget-labels"
import { newKey, type Delivered } from "../lib/widget-taps"
import type { TapNotice } from "../pages/home-model"
import { namesOf, pageNotice, partsOf, widgetIn } from "../pages/pages-model"
import { AsOf, CardLink } from "./card-link"
import type { CardProps } from "./card-props"
import {
  cardPress,
  PAGE_PRESS,
  PAGE_READ,
  pressThrough,
  readLivePage,
  readPageAnswer,
  watchLive,
  type LivePage,
} from "./live-model"
import { webLink } from "./sign-in-model"
import { Unreadable } from "./unreadable"

// The kit's words for Markdown, named here: the module of all of them does not fit a card.
const markdownLabels = {
  codeLabel: t("ui.markdownView.codeLabel"),
  copyLabel: t("ui.markdownView.copyLabel"),
  copiedLabel: t("ui.markdownView.copiedLabel"),
  moreLines: (count: number) => t("ui.markdownView.moreLines", { count }),
}

const pressedText = {
  done: "pages.pressed.done",
  started: "pages.pressed.started",
  waiting: "pages.pressed.waiting",
  denied: "pages.pressed.denied",
  failed: "pages.pressed.failed",
  lost: "pages.pressed.lost",
} as const

const variants = ["primary", "secondary", "brand", "agent", "danger", "ghost"] as const
const dataImage = /^data:image\/(?:png|jpeg);base64,[A-Za-z0-9+/]+={0,2}$/
const mediaImage = /^\/media\/[a-f0-9]{64}$/

export interface LivePageProps extends Pick<CardProps, "open" | "panel"> {
  first: LivePage
  read?: () => Promise<LivePage | undefined>
  /** Absent when whoever looks may not press. */
  press?: (tap: string) => Promise<Delivered<PageAnswer>>
  follow?: (link: string) => void
}

interface Scope {
  page: LivePage
  sending: string | undefined
  onPress?: (tap: string, label: string) => void
  onPanelOnly?: (label: string) => void
}

const pictureOf = (src: string | undefined, panel: boolean) =>
  src && (dataImage.test(src) || (panel && mediaImage.test(src))) ? src : undefined

function Pressed({ scope, tap }: { scope: Scope; tap: string }) {
  const state = scope.page.pressed[tap]
  if (!state) return null
  const bad = state.status === "failed" || state.status === "denied" || state.status === "lost"
  return (
    <span className={bad ? "text-xs text-danger" : "text-xs text-muted-foreground"}>
      {t(pressedText[state.status], { time: clock(state.at) })}
    </span>
  )
}

function PressButton({ scope, block }: { scope: Scope; block: { tap?: string; label?: string; variant?: string } }) {
  const { tap, label = "" } = block
  const variant = variants.find((v) => v === block.variant)
  return (
    <span className="flex min-w-0 flex-wrap items-center gap-2">
      <Button
        size="sm"
        variant={variant}
        disabled={!tap || !scope.onPress || scope.page.paused}
        loading={tap !== undefined && (scope.sending === tap || scope.page.pressed[tap]?.status === "started")}
        onClick={() => tap && scope.onPress?.(tap, label)}
      >
        <bdi>{label}</bdi>
      </Button>
      {tap && <Pressed scope={scope} tap={tap} />}
    </span>
  )
}

function InPanel({ label }: { label: string }) {
  return (
    <p className="text-sm text-muted-foreground" dir="auto">
      {t("cards.live.inPanel", { name: label })}
    </p>
  )
}

function GridItem({ item, scope, panel }: { item: PageItem; scope: Scope; panel: boolean }) {
  const src = pictureOf(item.image, panel)
  return (
    <Panel as="li" padding="sm">
      {src && <img src={src} alt="" className="aspect-square w-full rounded-lg bg-muted object-contain" />}
      <div className="flex min-w-0 items-start gap-2">
        <b className="min-w-0 flex-1 text-sm [overflow-wrap:anywhere]" dir="auto">
          {item.title}
        </b>
        {item.value && <bdi className="text-sm font-semibold tabular-nums">{item.value}</bdi>}
      </div>
      {item.detail && (
        <p className="text-xs text-muted-foreground [overflow-wrap:anywhere]" dir="auto">
          {item.detail}
        </p>
      )}
      {item.tag && (
        <Tag className="justify-self-start">
          <bdi>{item.tag}</bdi>
        </Tag>
      )}
      {item.button && <PressButton scope={scope} block={{ tap: item.button.tap, label: item.button.label }} />}
    </Panel>
  )
}

function WidgetBlock({ block, scope }: { block: PageBlock; scope: Scope }) {
  const kit = widgetIn(block)
  if (!kit) return null
  return (
    <WidgetView
      {...widgetProps.widgetCard}
      widget={kit}
      blockLabels={blockLabels}
      className="h-full"
      onAction={(action, path, value) => {
        const press = cardPress(kit, block.widget, block.taps, { path, action, value })
        if (press?.kind === "send") scope.onPress?.(press.tap, press.label)
        else if (press?.kind === "panel") scope.onPanelOnly?.(press.label)
      }}
    />
  )
}

// Plain buttons instead of the kit's tabs, whose parts do not fit a card beside the widget kit.
function TabsBlock({ block, scope, panel }: { block: PageBlock; scope: Scope; panel: boolean }) {
  const tabs = block.tabs ?? []
  const keys = namesOf(tabs.map((tab) => tab.label))
  const [open, setOpen] = useState(0)
  const shown = tabs[open] ?? tabs[0]
  return (
    <div className="grid min-w-0 gap-3">
      <div className="flex min-w-0 flex-wrap gap-1.5">
        {tabs.map((tab, i) => (
          <Button
            key={keys[i]}
            size="sm"
            variant={tab === shown ? "secondary" : "ghost"}
            aria-pressed={tab === shown}
            onClick={() => setOpen(i)}
          >
            <bdi>{tab.label}</bdi>
          </Button>
        ))}
      </div>
      {shown && <Blocks blocks={shown.blocks} scope={scope} panel={panel} />}
    </div>
  )
}

function Block({ block, scope, panel }: { block: PageBlock; scope: Scope; panel: boolean }): ReactNode {
  switch (block.type) {
    case "text":
      return <MarkdownView {...markdownLabels} headingAs="h3" text={block.text ?? ""} />
    case "heading":
      return (
        <h3 className={block.level === 3 ? "text-sm font-semibold" : "text-base font-semibold"} dir="auto">
          {block.text}
        </h3>
      )
    case "image": {
      const src = pictureOf(block.src, panel)
      return src ? (
        <figure className="grid min-w-0 justify-items-start gap-1">
          <img src={src} alt={block.alt ?? ""} className="max-h-96 max-w-full rounded-xl object-contain" />
          {block.caption && (
            <figcaption className="text-xs text-muted-foreground" dir="auto">
              {block.caption}
            </figcaption>
          )}
        </figure>
      ) : null
    }
    case "button":
      return block.from || (block.fields?.length ?? 0) > 0 ? (
        <InPanel label={block.label ?? ""} />
      ) : (
        <PressButton scope={scope} block={block} />
      )
    case "grid":
      return (block.items ?? []).length === 0 ? (
        <p className="text-sm text-muted-foreground" dir="auto">
          {block.empty || t("home.widget.empty")}
        </p>
      ) : (
        <ul className="grid min-w-0 grid-cols-[repeat(auto-fill,minmax(11rem,1fr))] gap-3">
          {(block.items ?? []).map((item) => (
            <GridItem key={item.id} item={item} scope={scope} panel={panel} />
          ))}
        </ul>
      )
    case "tabs":
      return <TabsBlock block={block} scope={scope} panel={panel} />
    case "table":
      return <InPanel label={block.title || t("pages.table.label")} />
    case "ask":
      return <InPanel label={block.label || t("cards.live.ask")} />
    case "capture":
      return <InPanel label={block.label || t("cards.live.capture")} />
    default:
      return <Callout tone="warn">{t("pages.unknown")}</Callout>
  }
}

function Blocks({ blocks, scope, panel }: { blocks: readonly PageBlock[]; scope: Scope; panel: boolean }) {
  return (
    <div className="grid min-w-0 content-start gap-4">
      {partsOf(blocks).map((part) =>
        part.kind === "block" ? (
          <Block key={part.key} block={part.block} scope={scope} panel={panel} />
        ) : (
          <div
            key={part.key}
            className="grid min-w-0 auto-rows-42 grid-cols-[repeat(auto-fill,minmax(10.5rem,1fr))] gap-3.5"
          >
            {part.blocks.map((block, i) => (
              <WidgetBlock key={block.widget?.id ?? i} block={block} scope={scope} />
            ))}
          </div>
        ),
      )}
    </div>
  )
}

const later = (ms: number, f: () => void) => {
  const timer = setTimeout(f, ms)
  return () => clearTimeout(timer)
}

/** A page as it is now, read again while the card is open. Tables, questions and pictures to take stay in the panel. */
export function LivePageView({ first, read, press, follow, open, panel }: LivePageProps) {
  const [page, setPage] = useState(first)
  const [stopped, setStopped] = useState(false)
  const [sending, setSending] = useState<string>()
  const [notice, setNotice] = useState<TapNotice>()
  const reread = useEffectEvent(async () => (read ? read() : undefined))
  const canRead = read !== undefined
  useEffect(() => {
    if (!canRead) return undefined
    return watchLive({
      read: () => reread(),
      after: later,
      hidden: () => document.hidden,
      now: () => Date.now(),
      onView: setPage,
      onStop: () => setStopped(true),
    })
  }, [canRead])

  const onPress = press
    ? async (tap: string, label: string) => {
        if (sending) return
        setSending(tap)
        setNotice(undefined)
        const out = await press(tap)
        setSending(undefined)
        setNotice(pageNotice(out, label))
        if (out.kind === "answer" && out.answer.outcome === "open" && out.answer.open) follow?.(out.answer.open)
        const fresh = await read?.().catch(() => undefined)
        if (fresh) setPage(fresh)
      }
    : undefined
  const scope: Scope = {
    page,
    sending,
    onPress: onPress && ((tap, label) => void onPress(tap, label)),
    onPanelOnly: (label) => setNotice({ ok: false, text: t("cards.live.inPanel", { name: label }) }),
  }
  return (
    <section className="grid min-w-0 gap-3 p-3" aria-label={t("cards.live.page", { title: page.title })}>
      <h3 className="min-w-0 text-sm font-semibold [overflow-wrap:anywhere]" dir="auto">
        {page.title}
      </h3>
      {page.paused && <Callout tone="warn">{t("pages.paused.description")}</Callout>}
      {page.error && (
        <Callout tone="warn">
          <span dir="auto">{t("skillsp.view.error", { reason: page.error })}</span>
        </Callout>
      )}
      {notice && (
        <p role="status" className={notice.ok ? "text-sm text-muted-foreground" : "text-sm text-danger"}>
          {notice.text}
        </p>
      )}
      {page.drawn ? (
        <Blocks blocks={page.blocks} scope={scope} panel={panel === true} />
      ) : (
        <p className="text-sm text-muted-foreground">
          {t(page.waiting ? "pages.waiting.params" : "pages.waiting.description")}
        </p>
      )}
      <div className="grid min-w-0 gap-1 text-xs text-muted-foreground">
        {!press && <p>{t("cards.live.ownerOnly")}</p>}
        {page.imagesLeftOut && <p>{t("cards.live.imagesNote")}</p>}
        {stopped ? <p>{t("cards.live.stopped")}</p> : <AsOf at={page.readAt} />}
      </div>
      <CardLink link={page.link} open={open} panel={panel}>
        {t("cards.live.openPage")}
      </CardLink>
    </section>
  )
}

/** The page card for hosts of MCP Apps: it reads and presses through the tools the card may call. */
export function PageCard({ data, images, call, open, panel }: CardProps) {
  const first = useMemo(() => readLivePage(data, images), [data, images])
  if (!first) return <Unreadable />
  const at = { skill: first.skill, page: first.name, params: first.params || undefined }
  const read = call
    ? async () => {
        const r = await call(PAGE_READ, at)
        return readLivePage(r.data, r.images)
      }
    : undefined
  const press =
    call && first.canPress
      ? (tap: string) => pressThrough(call, PAGE_PRESS, { ...at, action: tap, key: newKey() }, readPageAnswer)
      : undefined
  const follow = (link: string) => {
    const url = webLink(link)
    if (url) open?.(url)
  }
  return <LivePageView first={first} read={read} press={press} follow={follow} open={open} panel={panel} />
}
