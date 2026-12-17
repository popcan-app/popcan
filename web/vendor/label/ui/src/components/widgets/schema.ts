import type { AppColor } from "../launcher/tint"
import type { MeterTone } from "../meter"
import type { Status } from "../status-dot"
import type { WidgetAccent, WidgetTone } from "./accent"
import type { WalletTone } from "./wallet-face"
import type { WidgetSize } from "./widget-card"
import type { WidgetChartKind, WidgetChartTone } from "./widget-chart"
import type { WidgetFaceBlock, WidgetFaceDef } from "./face/schema"
import { faceBlockTypes } from "./face/schema"

export const widgetSchemaVersion = 1

function every<T extends string>() {
  return <const L extends readonly T[]>(list: L & ([T] extends [L[number]] ? unknown : never)): L => list
}

export const widgetAccents = every<WidgetAccent>()(["primary", "brand", "agent", "ok", "warn", "danger"])
export const widgetTones = every<WidgetTone>()(["plain", "tint", "solid"])
export const widgetSizes = every<WidgetSize>()(["s", "m", "l", "w"])
export const widgetStatuses = every<Status>()(["ok", "busy", "warn", "error", "off"])
export const walletTones = every<WalletTone>()(["brand", "primary", "agent", "danger", "stage", "paper"])
export const walletColors = every<AppColor>()([
  "green",
  "amber",
  "blue",
  "yellow",
  "violet",
  "teal",
  "orange",
  "slate",
  "pink",
  "red",
  "sky",
  "emerald",
  "indigo",
  "purple",
  "gold",
  "charcoal",
  "brown",
])
export const meterTones = every<MeterTone>()(["primary", "agent", "ok", "warn", "danger"])
export const widgetButtonVariants = ["primary", "secondary", "brand", "agent", "danger", "ghost"] as const
export const widgetValueChartKinds = ["line", "spark", "bar"] as const
export const widgetChartKinds = every<WidgetChartKind>()(["line", "spark", "bar", "stacked-bar"])
export const widgetChartTones = every<WidgetChartTone>()(["primary", "agent", "ok", "warn", "brand", "danger", "muted"])
export const widgetStatVariants = ["widget", "tile"] as const
export const widgetProgressVariants = ["ring", "mini"] as const
export const widgetIcons = [
  "bell",
  "bot",
  "calendar",
  "camera",
  "car",
  "chart",
  "clock",
  "coins",
  "credit-card",
  "gift",
  "globe",
  "hard-drive",
  "heart",
  "list-checks",
  "map-pin",
  "message",
  "package",
  "play",
  "quote",
  "refresh",
  "shield",
  "shopping-cart",
  "sparkles",
  "star",
  "ticket",
  "train",
  "wallet",
  "zap",
] as const
export const actionFieldKinds = ["text", "number", "select", "switch"] as const

export type WidgetIconName = (typeof widgetIcons)[number]
export type WidgetButtonVariant = (typeof widgetButtonVariants)[number]
export type WidgetChartKindName = (typeof widgetChartKinds)[number]
export type WidgetValueChartKindName = (typeof widgetValueChartKinds)[number]
export type WidgetChartToneName = (typeof widgetChartTones)[number]

export interface WidgetFieldOptionDef {
  value: string
  label: string
}

export interface WidgetFieldDef {
  kind: (typeof actionFieldKinds)[number]
  name: string
  label: string
  description?: string
  required?: boolean
  placeholder?: string
  maxLength?: number
  multiline?: boolean
  min?: number
  max?: number
  step?: number
  unit?: string
  options?: WidgetFieldOptionDef[]
}

export interface WidgetTextBlock {
  type: "text"
  text: string
}

export interface WidgetRingDef {
  value: number
  max?: number
  label: string
}

export interface WidgetStatBlock {
  type: "stat"
  value: string
  unit?: string
  delta?: string
  caption?: string
  variant?: (typeof widgetStatVariants)[number]
  ring?: WidgetRingDef
}

export interface WidgetProgressBlock {
  type: "progress"
  value: number
  max?: number
  label: string
  valueText?: string
  suffix?: string
  caption?: string
  variant?: (typeof widgetProgressVariants)[number]
}

export interface WidgetTierBlock {
  type: "tier"
  name: string
  value: number
  max?: number
  label: string
  next?: string
}

export interface WidgetListItemDef {
  id: string
  title: string
  detail?: string
  value?: string
  status?: Status
  statusLabel?: string
  image?: string
}

export interface WidgetListBlock {
  type: "list"
  items: WidgetListItemDef[]
  maxItems?: number
  empty?: string
  mono?: boolean
}

export interface WidgetValueChartBlock {
  type: "chart"
  kind: WidgetValueChartKindName
  values: number[]
  labels?: string[]
  label: string
  bleed?: boolean
  empty?: string
}

export interface WidgetChartSeriesDef {
  id: string
  label: string
  tone?: WidgetChartToneName
  values: number[]
}

export interface WidgetStackedChartBlock {
  type: "chart"
  kind: "stacked-bar"
  series: WidgetChartSeriesDef[]
  labels?: string[]
  label: string
  empty?: string
  startLabel?: string
  endLabel?: string
}

export type WidgetChartBlock = WidgetValueChartBlock | WidgetStackedChartBlock

export interface WidgetQrDef {
  kind: "qr"
  modules: string[]
  label: string
  caption?: string
}

export interface WidgetBarcodeDef {
  kind: "barcode"
  bars: number[]
  label: string
  caption?: string
}

export type WidgetCodeDef = WidgetQrDef | WidgetBarcodeDef

export type WidgetCodeBlock = { type: "code" } & WidgetCodeDef

export interface WidgetImageBlock {
  type: "image"
  src: string
  alt: string
}

export interface WidgetButtonBlock {
  type: "button"
  label: string
  action: string
  variant?: WidgetButtonVariant
  fields?: WidgetFieldDef[]
}

export interface WidgetRowBlock {
  type: "row"
  blocks: WidgetBlock[]
}

export interface WidgetDividerBlock {
  type: "divider"
}

export interface WidgetUpdatedBlock {
  type: "updated"
  at?: number
  by?: string
}

export interface WidgetCaptionBlock {
  type: "caption"
  title: string
  detail?: string
}

export type WidgetRingBlock = { type: "ring" } & WidgetRingDef

export interface WidgetCtaBlock {
  type: "cta"
  icon: WidgetIconName
  text: string
  label: string
  action: string
  fields?: WidgetFieldDef[]
}

export interface WidgetShortcutDef {
  id: string
  label: string
  icon: WidgetIconName
  action: string
  accent?: WidgetAccent
  title?: string
}

export interface WidgetShortcutsBlock {
  type: "shortcuts"
  items: WidgetShortcutDef[]
}

export interface WidgetShotDef {
  id: string
  label: string
  src?: string
  failed?: boolean
  action?: string
}

export interface WidgetGalleryBlock {
  type: "gallery"
  items: WidgetShotDef[]
}

export interface WidgetStampsDef {
  have: number
  of: number
  label: string
}

export interface WidgetMeterDef {
  value: number
  max?: number
  label: string
  tone?: MeterTone
}

export interface WalletPassBody {
  id: string
  name: string
  subtitle?: string
  tone?: WalletTone
  color?: AppColor
  icon?: WidgetIconName
  number?: string
  revealNumber?: boolean
  balance?: string
  unit?: string
  note?: string
  stamps?: WidgetStampsDef
  meter?: WidgetMeterDef
  code?: WidgetCodeDef
}

export interface WalletPass extends WalletPassBody {
  version: 1
}

export interface WidgetWalletBlock {
  type: "wallet"
  pass: WalletPassBody
}

export type WidgetBlock =
  | WidgetTextBlock
  | WidgetStatBlock
  | WidgetProgressBlock
  | WidgetTierBlock
  | WidgetListBlock
  | WidgetChartBlock
  | WidgetCodeBlock
  | WidgetImageBlock
  | WidgetButtonBlock
  | WidgetRowBlock
  | WidgetDividerBlock
  | WidgetUpdatedBlock
  | WidgetCaptionBlock
  | WidgetRingBlock
  | WidgetCtaBlock
  | WidgetShortcutsBlock
  | WidgetGalleryBlock
  | WidgetWalletBlock
  | WidgetFaceBlock

export type WidgetBlockType = WidgetBlock["type"]

export const widgetBlockTypes = every<WidgetBlockType>()([
  "text",
  "stat",
  "progress",
  "tier",
  "list",
  "chart",
  "code",
  "image",
  "button",
  "row",
  "divider",
  "updated",
  "caption",
  "ring",
  "cta",
  "shortcuts",
  "gallery",
  "wallet",
  ...faceBlockTypes,
])

export interface WidgetDefinition {
  version: 1
  id: string
  title: string
  icon?: WidgetIconName
  accent?: WidgetAccent
  tone?: WidgetTone
  size?: WidgetSize
  hideHeader?: boolean
  flush?: boolean
  mono?: boolean
  maker?: string
  updatedAt?: number
  face?: WidgetFaceDef
  blocks: WidgetBlock[]
}
