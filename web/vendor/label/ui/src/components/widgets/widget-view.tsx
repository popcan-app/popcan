import {
  Bell,
  Bot,
  Calendar,
  Camera,
  Car,
  ChartLine,
  Clock,
  Coins,
  CreditCard,
  Gift,
  Globe,
  HardDriveDownload,
  Heart,
  ListChecks,
  MapPin,
  MessageCircle,
  Package,
  Play,
  Quote,
  RefreshCw,
  Shield,
  ShoppingCart,
  Sparkles,
  Star,
  Ticket,
  TrainFront,
  Wallet,
  Zap,
  type LucideIcon,
} from "lucide-react"
import type { ReactNode } from "react"
import { Meter } from "../meter"
import type { ModuleMatrix } from "./code-matrix"
import type { FaceLabels } from "./face/context"
import type { FaceTapValue } from "./face/nodes"
import { WidgetFace, type WidgetFaceProps } from "./face/widget-face"
import type {
  WalletPassBody,
  WidgetBlock,
  WidgetCodeDef,
  WidgetDefinition,
  WidgetIconName,
  WidgetRingDef,
} from "./schema"
import { WalletFace, WalletStamps, type WalletFaceProps } from "./wallet-face"
import {
  type WidgetListProps,
  type WidgetUpdatedProps,
  WidgetButton,
  WidgetCard,
  WidgetDivider,
  WidgetImage,
  WidgetList,
  WidgetProgress,
  WidgetRow,
  WidgetStat,
  WidgetText,
  WidgetTier,
  WidgetUpdated,
  type WidgetCardProps,
} from "./widget-card"
import { WidgetChart, type WidgetChartProps } from "./widget-chart"
import { WidgetCode } from "./widget-code"
import {
  WidgetCaption,
  WidgetCta,
  WidgetGallery,
  WidgetRing,
  WidgetShortcuts,
  type WidgetGalleryProps,
} from "./widget-tiles"

export interface WidgetBlockLabels {
  list?: Pick<WidgetListProps, "moreLabel" | "empty">
  chart?: Pick<WidgetChartProps, "empty" | "categoryHeader" | "totalHeader">
  gallery?: Pick<WidgetGalleryProps, "failedLabel">
  updated?: WidgetUpdatedProps["labels"]
  wallet?: Pick<WalletFaceProps, "numberLabel">
  face?: Partial<FaceLabels>
}

const icons: Record<WidgetIconName, LucideIcon> = {
  bell: Bell,
  bot: Bot,
  calendar: Calendar,
  camera: Camera,
  car: Car,
  chart: ChartLine,
  clock: Clock,
  coins: Coins,
  "credit-card": CreditCard,
  gift: Gift,
  globe: Globe,
  "hard-drive": HardDriveDownload,
  heart: Heart,
  "list-checks": ListChecks,
  "map-pin": MapPin,
  message: MessageCircle,
  package: Package,
  play: Play,
  quote: Quote,
  refresh: RefreshCw,
  shield: Shield,
  "shopping-cart": ShoppingCart,
  sparkles: Sparkles,
  star: Star,
  ticket: Ticket,
  train: TrainFront,
  wallet: Wallet,
  zap: Zap,
}

export function WidgetIcon({ name }: { name: WidgetIconName }) {
  const Icon = icons[name]
  return <Icon aria-hidden />
}

function iconNode(name: WidgetIconName | undefined): ReactNode {
  return name === undefined ? undefined : <WidgetIcon name={name} />
}

export type WidgetActionHandler = (actionId: string, blockPath: string, value?: FaceTapValue) => void

function qrMatrix(rows: readonly string[]): ModuleMatrix {
  return rows.map((row) => Array.from(row, (char) => char === "1"))
}

function CodeView({ code }: { code: WidgetCodeDef }) {
  return code.kind === "qr" ? (
    <WidgetCode kind="qr" modules={qrMatrix(code.modules)} label={code.label} caption={code.caption} />
  ) : (
    <WidgetCode kind="barcode" bars={code.bars} label={code.label} caption={code.caption} />
  )
}

function ringNode(ring: WidgetRingDef | undefined): ReactNode {
  return ring && <WidgetRing value={ring.value} max={ring.max} label={ring.label} />
}

function codeNode(code: WidgetCodeDef | undefined): ReactNode {
  return code && <CodeView code={code} />
}

interface BlockContext {
  labels: WidgetBlockLabels
  onAction?: WidgetActionHandler
  now?: number
  revealNumbers?: boolean
  mono?: boolean
}

function Block({ block, path, context }: { block: WidgetBlock; path: string; context: BlockContext }): ReactNode {
  const { onAction, now, labels } = context
  switch (block.type) {
    case "text":
      return <WidgetText>{block.text}</WidgetText>
    case "stat": {
      return (
        <WidgetStat
          value={block.value}
          unit={block.unit}
          delta={block.delta}
          caption={block.caption}
          variant={block.variant}
          aside={ringNode(block.ring)}
        />
      )
    }
    case "progress":
      return (
        <WidgetProgress
          value={block.value}
          max={block.max}
          label={block.label}
          valueText={block.valueText}
          suffix={block.suffix}
          caption={block.caption}
          variant={block.variant}
        />
      )
    case "tier":
      return <WidgetTier name={block.name} value={block.value} max={block.max} label={block.label} next={block.next} />
    case "list":
      return (
        <WidgetList
          {...labels.list}
          items={block.items}
          maxItems={block.maxItems}
          empty={block.empty ?? labels.list?.empty}
          mono={block.mono ?? context.mono}
        />
      )
    case "chart":
      if (block.kind === "stacked-bar")
        return (
          <WidgetChart
            {...labels.chart}
            kind="stacked-bar"
            series={block.series}
            labels={block.labels}
            label={block.label}
            empty={block.empty ?? labels.chart?.empty}
            startLabel={block.startLabel}
            endLabel={block.endLabel}
          />
        )
      return (
        <WidgetChart
          {...labels.chart}
          kind={block.kind}
          values={block.values}
          labels={block.labels}
          label={block.label}
          bleed={block.bleed}
          empty={block.empty ?? labels.chart?.empty}
        />
      )
    case "code":
      return <CodeView code={block} />
    case "image":
      return <WidgetImage src={block.src} alt={block.alt} referrerPolicy="no-referrer" />
    case "button":
      return (
        <WidgetButton variant={block.variant} onClick={() => onAction?.(block.action, path)}>
          <span className="min-w-0 truncate" dir="auto">
            {block.label}
          </span>
        </WidgetButton>
      )
    case "row":
      return (
        <WidgetRow>
          <Blocks blocks={block.blocks} path={`${path}.blocks`} context={context} />
        </WidgetRow>
      )
    case "divider":
      return <WidgetDivider />
    case "updated":
      return <WidgetUpdated labels={labels.updated} at={block.at} now={now} by={block.by} />
    case "caption":
      return <WidgetCaption title={block.title} detail={block.detail} />
    case "ring":
      return <WidgetRing value={block.value} max={block.max} label={block.label} />
    case "cta":
      return (
        <WidgetCta
          icon={iconNode(block.icon)}
          text={block.text}
          action={block.label}
          onAction={() => onAction?.(block.action, path)}
        />
      )
    case "shortcuts":
      return (
        <WidgetShortcuts
          items={block.items.map((item) => ({ ...item, icon: iconNode(item.icon) }))}
          maxItems={block.items.length}
          onRun={(id) => {
            const item = block.items.find((candidate) => candidate.id === id)
            if (item) onAction?.(item.action, path)
          }}
        />
      )
    case "gallery":
      return (
        <WidgetGallery
          {...labels.gallery}
          items={block.items}
          onOpen={(id) => {
            const action = block.items.find((candidate) => candidate.id === id)?.action
            if (action) onAction?.(action, path)
          }}
        />
      )
    case "wallet":
      return <WalletPassView {...labels.wallet} pass={block.pass} fill revealNumber={context.revealNumbers} />
    default:
      return block.fallback ? <WidgetText>{block.fallback}</WidgetText> : null
  }
}

function Blocks({ blocks, path, context }: { blocks: readonly WidgetBlock[]; path: string; context: BlockContext }) {
  return blocks.map((block, position) => {
    const blockPath = `${path}.${position}`
    return <Block key={blockPath} block={block} path={blockPath} context={context} />
  })
}

export interface WidgetViewProps
  extends
    Omit<WidgetCardProps, "title" | "icon" | "children">,
    Pick<WidgetFaceProps, "values" | "onReveal" | "platform" | "frame" | "paged"> {
  widget: WidgetDefinition
  onAction?: WidgetActionHandler
  now?: number
  formatUpdated?: (at: number) => string
  revealNumbers?: boolean
  blockLabels?: WidgetBlockLabels
}

const noLabels: WidgetBlockLabels = {}

function WidgetView({
  widget,
  blockLabels = noLabels,
  onAction,
  now,
  formatUpdated,
  revealNumbers,
  tone,
  accent,
  size,
  hideHeader,
  flush,
  mono,
  maker,
  updated,
  values,
  onReveal,
  platform,
  frame,
  paged,
  ...props
}: WidgetViewProps) {
  if (widget.face) {
    const {
      menu,
      menuShown,
      className,
      style,
      loading,
      error,
      footer,
      badge: _badge,
      aside: _aside,
      tile: _tile,
      flat: _flat,
      makerLabel: _makerLabel,
      ...native
    } = props
    if (!loading && !error)
      return (
        <WidgetFace
          widget={widget}
          size={size}
          values={values}
          onReveal={onReveal}
          platform={platform}
          frame={frame}
          paged={paged}
          now={now}
          onAction={onAction}
          labels={blockLabels.face}
          menu={menu}
          menuShown={menuShown}
          footer={footer}
          className={className}
          style={style}
          {...native}
        />
      )
  }
  const updatedShown =
    updated ?? (widget.updatedAt !== undefined && formatUpdated ? formatUpdated(widget.updatedAt) : undefined)
  const monoShown = mono ?? widget.mono
  return (
    <WidgetCard
      data-widget-id={widget.id}
      title={widget.title}
      icon={iconNode(widget.icon)}
      tone={tone ?? widget.tone}
      accent={accent ?? widget.accent}
      size={size ?? widget.size}
      hideHeader={hideHeader ?? widget.hideHeader}
      flush={flush ?? widget.flush}
      mono={monoShown}
      maker={maker ?? widget.maker}
      updated={updatedShown}
      {...props}
    >
      <Blocks
        blocks={widget.blocks}
        path="blocks"
        context={{ labels: blockLabels, onAction, now, revealNumbers, mono: monoShown }}
      />
    </WidgetCard>
  )
}

export interface WalletPassViewProps extends Omit<
  WalletFaceProps,
  "name" | "subtitle" | "tone" | "color" | "logo" | "number" | "balance" | "unit" | "code" | "children"
> {
  pass: WalletPassBody
}

function WalletPassView({ pass, revealNumber, compact, ...props }: WalletPassViewProps) {
  const body = [
    pass.note && (
      <p key="note" dir="auto" className="min-w-0">
        {pass.note}
      </p>
    ),
    pass.stamps && <WalletStamps key="stamps" have={pass.stamps.have} of={pass.stamps.of} label={pass.stamps.label} />,
    pass.meter && (
      <Meter
        key="meter"
        value={pass.meter.value}
        max={pass.meter.max}
        label={pass.meter.label}
        tone={pass.meter.tone}
        className="bg-current/20"
      />
    ),
  ].filter(Boolean)
  return (
    <WalletFace
      data-pass-id={pass.id}
      name={pass.name}
      subtitle={pass.subtitle}
      tone={pass.tone}
      color={pass.color}
      logo={iconNode(pass.icon)}
      number={pass.number}
      revealNumber={revealNumber ?? pass.revealNumber}
      balance={pass.balance}
      unit={pass.unit}
      compact={compact}
      code={codeNode(pass.code)}
      {...props}
    >
      {body.length > 0 && <div className="grid min-w-0 gap-1.5">{body}</div>}
    </WalletFace>
  )
}

export { WalletPassView, WidgetView }
