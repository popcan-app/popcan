import { Button, Panel, Tag, WidgetView } from "@popcan/ui"
import { useState } from "react"
import type { PageBlock, PageItem } from "../api/api.gen"
import { t } from "../i18n"
import { widgetProps } from "../i18n/kit-widgets.gen"
import { blockLabels } from "../lib/widget-labels"
import { namesOf, partsOf, widgetIn } from "../pages/pages-model"

const dataImage = /^data:image\/(?:png|jpeg);base64,[A-Za-z0-9+/]+={0,2}$/
const mediaImage = /^\/media\/[a-f0-9]{64}$/

const pictureOf = (src: string | undefined, panel: boolean) =>
  src && (dataImage.test(src) || (panel && mediaImage.test(src))) ? src : undefined

function InPanel({ label }: { label: string }) {
  return (
    <p className="text-sm text-muted-foreground" dir="auto">
      {t("cards.live.inPanel", { name: label })}
    </p>
  )
}

function Still({ label }: { label: string }) {
  return (
    <Button size="sm" disabled className="justify-self-start">
      <bdi>{label}</bdi>
    </Button>
  )
}

function Item({ item, panel }: { item: PageItem; panel: boolean }) {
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
      {item.button && <Still label={item.button.label} />}
    </Panel>
  )
}

function Tabs({ block, panel }: { block: PageBlock; panel: boolean }) {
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
      {shown && <StillPageBlocks blocks={shown.blocks} panel={panel} />}
    </div>
  )
}

function Block({ block, panel }: { block: PageBlock; panel: boolean }) {
  switch (block.type) {
    case "text":
      return (
        <p className="text-sm whitespace-pre-wrap [overflow-wrap:anywhere]" dir="auto">
          {block.text}
        </p>
      )
    case "heading":
      return (
        <h5 className={block.level === 3 ? "text-sm font-semibold" : "text-base font-semibold"} dir="auto">
          {block.text}
        </h5>
      )
    case "image": {
      const src = pictureOf(block.src, panel)
      return src ? (
        <img src={src} alt={block.alt ?? ""} className="max-h-96 max-w-full rounded-xl object-contain" />
      ) : null
    }
    case "button":
      return <Still label={block.label ?? ""} />
    case "grid":
      return (block.items ?? []).length === 0 ? (
        <p className="text-sm text-muted-foreground" dir="auto">
          {block.empty || t("home.widget.empty")}
        </p>
      ) : (
        <ul className="grid min-w-0 grid-cols-[repeat(auto-fill,minmax(11rem,1fr))] gap-3">
          {(block.items ?? []).map((item) => (
            <Item key={item.id} item={item} panel={panel} />
          ))}
        </ul>
      )
    case "tabs":
      return <Tabs block={block} panel={panel} />
    case "table":
      return <InPanel label={block.title || t("pages.table.label")} />
    case "ask":
      return <InPanel label={block.label || t("cards.live.ask")} />
    case "capture":
      return <InPanel label={block.label || t("cards.live.capture")} />
    default:
      return null
  }
}

/** A page's blocks drawn once from sample data, with nothing to press: a preview of a variant. */
export function StillPageBlocks({ blocks, panel = false }: { blocks: readonly PageBlock[]; panel?: boolean }) {
  return (
    <div className="grid min-w-0 content-start gap-4">
      {partsOf(blocks).map((part) =>
        part.kind === "block" ? (
          <Block key={part.key} block={part.block} panel={panel} />
        ) : (
          <div
            key={part.key}
            className="grid min-w-0 auto-rows-42 grid-cols-[repeat(auto-fill,minmax(10.5rem,1fr))] gap-3.5"
          >
            {part.blocks.map((block, i) => {
              const kit = widgetIn(block)
              return kit ? (
                <WidgetView
                  {...widgetProps.widgetCard}
                  key={block.widget?.id ?? i}
                  widget={kit}
                  blockLabels={blockLabels}
                  className="h-full"
                />
              ) : null
            })}
          </div>
        ),
      )}
    </div>
  )
}
