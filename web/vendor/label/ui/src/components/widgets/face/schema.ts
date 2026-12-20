import type { WidgetArtName } from "@popcan/tokens/widget-art"
import type { WidgetPaletteName } from "@popcan/tokens/widgets"
import type { WidgetCodeDef, WidgetFieldDef } from "../schema"
import type { faceIconPaths } from "./icons"
import type { materialIconPaths } from "./material-icons"

export type MaterialIconName = `ms:${keyof typeof materialIconPaths}`
export type FaceIconName = keyof typeof faceIconPaths | MaterialIconName
export type { WidgetArtName, WidgetPaletteName }

export const faceLayouts = ["plain", "scene", "split", "side", "stack", "tiles", "code"] as const
export const faceFigures = [
  "ring",
  "gauge",
  "bars",
  "curve",
  "dots",
  "pills",
  "week",
  "month",
  "clock",
  "grid",
  "stack",
  "mosaic",
  "pie",
  "sun",
  "moon",
  "flight",
  "tide",
  "day",
  "range",
  "seats",
  "doors",
  "coaches",
  "sound",
] as const
export const faceScenes = ["sun", "heat", "cloud", "rain", "storm", "snow", "fog", "wind", "night", "box"] as const
export const faceTones = ["accent", "mid", "soft", "ink", "pill"] as const
export const faceShows = ["picture", "block", "rows", "buttons", "text"] as const
export const faceBlockTypes = [
  "scroll",
  "prompt",
  "check",
  "counter",
  "choice",
  "reveal",
  "timer",
  "steps",
  "heatmap",
  "split",
] as const

export type FaceLayout = (typeof faceLayouts)[number]
export type FaceFigureName = (typeof faceFigures)[number]
export type FaceSceneName = (typeof faceScenes)[number]
export type FaceTone = (typeof faceTones)[number]
export type FaceShow = (typeof faceShows)[number]
export type FaceBlockType = (typeof faceBlockTypes)[number]

export interface FacePart {
  label: string
  value: number
  text?: string
  tone?: FaceTone
}

export interface FaceSpan {
  from: number
  to: number
  tone?: FaceTone
}

export interface FaceRange {
  label: string
  low: number
  high: number
}

export interface FaceFigureDef {
  kind: "figure"
  figure: FaceFigureName
  label: string
  value?: number
  max?: number
  values?: number[]
  target?: number
  labels?: string[]
  marks?: number[]
  parts?: FacePart[]
  grid?: number[][]
  spans?: FaceSpan[]
  ranges?: FaceRange[]
  text?: string
  caption?: string
}

export interface FaceIconDef {
  kind: "icon"
  icon: FaceIconName
  tone?: FaceTone
}

export interface FaceArtDef {
  kind: "art"
  art: WidgetArtName
  ground?: boolean
}

export interface FaceSceneDef {
  kind: "scene"
  scene: FaceSceneName
  stamp?: string
}

export interface FaceFocus {
  x: number
  y: number
}

export interface FacePhotoDef {
  kind: "photo"
  src: string
  alt: string
  focus?: FaceFocus
  zoom?: number
  chip?: string
  blur?: string
  light?: string
  dark?: string
  average?: string
}

export interface FaceImageDef {
  src: string
  alt: string
  focus?: FaceFocus
  tag?: string
}

export interface FaceImagesDef {
  kind: "images"
  images: FaceImageDef[]
}

export interface FaceStreet {
  width?: number
  line: number[]
}

export interface FaceMapDef {
  kind: "map"
  source: "openstreetmap"
  streets: FaceStreet[]
  parks?: number[][]
  route?: number[]
  done?: number
  here?: FaceIconName
  end?: FaceIconName
  label: string
}

export interface FaceDrawShape {
  /** SVG path data on a 256 by 256 grid. */
  d: string
  fill?: FaceTone
  stroke?: FaceTone
  /** Stroke width on the 256 grid. */
  width?: number
}

export interface FaceDrawDef {
  kind: "draw"
  shapes: FaceDrawShape[]
  label?: string
}

export type FacePictureDef =
  | FaceFigureDef
  | FaceIconDef
  | FaceArtDef
  | FaceSceneDef
  | FacePhotoDef
  | FaceImagesDef
  | FaceMapDef
  | FaceDrawDef

export const facePictureKinds = ["figure", "icon", "art", "scene", "photo", "images", "map", "draw"] as const

export interface FaceRowDef {
  title: string
  short?: string
  detail?: string
  value?: string
  tag?: string
  icon?: FaceIconName
  image?: string
  initials?: string
  progress?: number
  done?: boolean
  strong?: boolean
  off?: boolean
  action?: string
}

export interface FaceButtonDef {
  label: string
  short?: string
  icon?: FaceIconName
  quiet?: boolean
  action: string
  fields?: WidgetFieldDef[]
}

export interface FaceWords {
  label?: string
  big?: string
  title?: string
  detail?: string
  note?: string
}

export interface FaceSizeDef extends FaceWords {
  rows?: FaceRowDef[]
  buttons?: FaceButtonDef[]
  show?: FaceShow
}

export interface WidgetFaceDef extends FaceWords {
  layout?: FaceLayout
  palette?: WidgetPaletteName
  color?: string
  alert?: boolean
  picture?: FacePictureDef
  /** Always open, so only with the code layout. A code behind a tap is a reveal block. */
  code?: WidgetCodeDef
  rows?: FaceRowDef[]
  rowsTitle?: string
  empty?: string
  buttons?: FaceButtonDef[]
  s?: FaceSizeDef
  m?: FaceSizeDef
  l?: FaceSizeDef
}

interface FaceBlock {
  fallback?: string
}

export interface FaceItemDef {
  id: string
  title: string
  detail?: string
  value?: string
  image?: string
  action?: string
}

export interface WidgetScrollBlock extends FaceBlock {
  type: "scroll"
  label?: string
  items: FaceItemDef[]
  empty?: string
}

export interface FaceCheckItem {
  id: string
  title: string
  detail?: string
  done?: boolean
}

export interface WidgetCheckBlock extends FaceBlock {
  type: "check"
  /** Names the block across versions, so what the owner tapped stays with it. */
  id?: string
  label?: string
  items: FaceCheckItem[]
  empty?: string
  /** Left out, the tap only changes what the widget shows. */
  action?: string
}

export interface WidgetCounterBlock extends FaceBlock {
  type: "counter"
  /** Names the block across versions, so what the owner tapped stays with it. */
  id?: string
  label: string
  value: number
  step?: number
  goal?: number
  unit?: string
  /** Left out, the tap only changes what the widget shows. */
  action?: string
  /** The step Undo takes back, written by the server. */
  undo?: number
}

export interface FaceOption {
  id: string
  label: string
}

export interface WidgetChoiceBlock extends FaceBlock {
  type: "choice"
  /** Names the block across versions, so what the owner tapped stays with it. */
  id?: string
  label: string
  options: FaceOption[]
  chosen?: string
  /** Left out, the tap only changes what the widget shows. */
  action?: string
}

export interface WidgetPromptBlock extends FaceBlock {
  type: "prompt"
  label: string
  placeholder?: string
  button: string
  to: string
  via?: string
  maxLength?: number
  action: string
}

export interface WidgetRevealBlock extends FaceBlock {
  type: "reveal"
  label: string
  button: string
  shape: "text" | "code"
}

export interface WidgetTimerBlock extends FaceBlock {
  type: "timer"
  label: string
  ends?: number
  starts?: number
  total?: number
  done?: string
}

export interface FaceStep {
  label: string
  icon?: FaceIconName
  detail?: string
}

export interface WidgetStepsBlock extends FaceBlock {
  type: "steps"
  label?: string
  items: FaceStep[]
  at: number
}

export interface WidgetHeatmapBlock extends FaceBlock {
  type: "heatmap"
  label: string
  grid: number[][]
  rows?: string[]
  columns?: string[]
}

export interface FaceShare {
  id: string
  label: string
  value: number
  text?: string
  done?: boolean
}

export interface WidgetSplitBlock extends FaceBlock {
  type: "split"
  label: string
  parts: FaceShare[]
}

export type WidgetFaceBlock =
  | WidgetScrollBlock
  | WidgetPromptBlock
  | WidgetCheckBlock
  | WidgetCounterBlock
  | WidgetChoiceBlock
  | WidgetRevealBlock
  | WidgetTimerBlock
  | WidgetStepsBlock
  | WidgetHeatmapBlock
  | WidgetSplitBlock

export const maxFaceRows = 12
export const maxFaceButtons = 2
export const maxFaceBlocks = 4
export const maxFaceParts = 12
export const maxFaceValues = 96
export const maxFaceGridRows = 12
export const maxFaceGridColumns = 31
export const maxFaceLevel = 4
export const maxFaceMarks = 31
export const maxFaceImages = 2
export const maxFaceStreets = 1500
export const maxFacePoints = 6000
export const maxFaceOptions = 6
export const maxFaceSteps = 10
export const maxFaceScroll = 50
export const maxFaceChecks = 30
export const maxDrawShapes = 16
export const maxDrawChars = 4096
export const maxDrawWidth = 32
export const faceDrawGrid = 256

export const faceWordCaps = { label: 80, big: 24, title: 120, detail: 160, note: 160 } as const
export const maxFaceShort = 24
export const maxFaceTag = 12
export const maxFaceName = 80
