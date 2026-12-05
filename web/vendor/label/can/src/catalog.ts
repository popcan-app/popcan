export const ICONS = {
  spark: "M12 2c.9 5.2 4.8 9.1 10 10-5.2.9-9.1 4.8-10 10-.9-5.2-4.8-9.1-10-10 5.2-.9 9.1-4.8 10-10z",
  bolt: "M13.5 2 4.5 13.5h6.2L9.5 22l9-11.5h-6.2z",
  heart:
    "M12 21s-7.5-4.6-9.6-9.2C.9 8.2 3 4.5 6.6 4.5c2.1 0 3.6 1.2 4.4 2.6.8-1.4 2.3-2.6 4.4-2.6 3.6 0 5.7 3.7 4.2 7.3C19.5 16.4 12 21 12 21z",
  star: "M12 2.5l2.9 6 6.6.9-4.8 4.6 1.2 6.5L12 17.4l-5.9 3.1 1.2-6.5L2.5 9.4l6.6-.9z",
  drop: "M12 2.2s7 7.4 7 12.6a7 7 0 0 1-14 0C5 9.6 12 2.2 12 2.2z",
  leaf: "M20.5 3.5C11 3.5 4 8.6 4 15.6c0 1.6.4 3 1 4.4 1.6-4.9 5-8.3 10-10.5-4 2.6-6.6 6-7.9 10.6 1 .6 2.3.9 3.6.9 6.9 0 9.8-6.4 9.8-17.5z",
  cloud: "M6.5 19.5a4.7 4.7 0 0 1-.7-9.35A6.2 6.2 0 0 1 17.6 9a4.6 4.6 0 0 1 .2 10.5z",
  phone: "M8 2h8a2.5 2.5 0 0 1 2.5 2.5v15A2.5 2.5 0 0 1 16 22H8a2.5 2.5 0 0 1-2.5-2.5v-15A2.5 2.5 0 0 1 8 2z",
  play: "M8.5 4.5v15l11.5-7.5z",
} as const

export type IconId = keyof typeof ICONS
export const ICON_IDS = Object.keys(ICONS) as IconId[]

export const COLORS: readonly { name: string; hex: string }[] = [
  { name: "Popcan red", hex: "#E8442E" },
  { name: "Cola", hex: "#7A1F1A" },
  { name: "Lime", hex: "#6FB33A" },
  { name: "Grape", hex: "#5B3FA0" },
  { name: "Ink", hex: "#1C1D22" },
  { name: "Cherry", hex: "#D7266B" },
  { name: "Tonic", hex: "#E9ECEF" },
  { name: "Sky", hex: "#2F7BE5" },
  { name: "Orange", hex: "#F28A1E" },
  { name: "Mint", hex: "#3FBFA0" },
]

export const LIDS = {
  silver: { name: "Silver", metal: "#d9dde2", stamp: "#535a61" },
  gold: { name: "Gold", metal: "#e2c27a", stamp: "#5f461a" },
  black: { name: "Black", metal: "#3a3d43", stamp: "#0e0f11" },
} as const

export type LidId = keyof typeof LIDS
export const LID_IDS = Object.keys(LIDS) as LidId[]

export interface Palette {
  base: string
  a: string
  b: string
  c: string
  ink: string
}

export type LabelFinish = "soft" | "gloss"
export type PatternId =
  | "ember"
  | "tidal"
  | "static"
  | "bloom"
  | "citrus"
  | "arcade"
  | "frost"
  | "jungle"
  | "sunset"
  | "circuit"
  | "confetti"
  | "midnight"

export interface Flavour {
  id: PatternId
  name: string
  pal: Palette
  finish: LabelFinish
  lid: LidId
  icon: IconId
}

export const FLAVOURS: readonly Flavour[] = [
  {
    id: "ember",
    name: "Ember",
    pal: { base: "#E8442E", a: "#FF9F1C", b: "#9E1B12", c: "#FFD6A5", ink: "#ffffff" },
    finish: "soft",
    lid: "silver",
    icon: "spark",
  },
  {
    id: "tidal",
    name: "Tidal",
    pal: { base: "#0FA3B1", a: "#B5F1F4", b: "#075E6B", c: "#F7F4EA", ink: "#ffffff" },
    finish: "gloss",
    lid: "silver",
    icon: "drop",
  },
  {
    id: "static",
    name: "Static",
    pal: { base: "#121316", a: "#7CFF4F", b: "#2B2E33", c: "#3DDC97", ink: "#ffffff" },
    finish: "soft",
    lid: "black",
    icon: "bolt",
  },
  {
    id: "bloom",
    name: "Bloom",
    pal: { base: "#F25C8A", a: "#FFD1DC", b: "#B8325E", c: "#FFF0F3", ink: "#ffffff" },
    finish: "soft",
    lid: "silver",
    icon: "heart",
  },
  {
    id: "citrus",
    name: "Citrus",
    pal: { base: "#FFC93C", a: "#FF8C42", b: "#FFF3B0", c: "#6A994E", ink: "#2B2118" },
    finish: "gloss",
    lid: "gold",
    icon: "leaf",
  },
  {
    id: "arcade",
    name: "Arcade",
    pal: { base: "#5B3FA0", a: "#FF4FD8", b: "#2A1B5C", c: "#43E8FF", ink: "#ffffff" },
    finish: "gloss",
    lid: "black",
    icon: "play",
  },
  {
    id: "frost",
    name: "Frost",
    pal: { base: "#F4F7FA", a: "#9DB4C8", b: "#D6E2EC", c: "#2F7BE5", ink: "#1C2733" },
    finish: "gloss",
    lid: "silver",
    icon: "cloud",
  },
  {
    id: "jungle",
    name: "Jungle",
    pal: { base: "#2D6A4F", a: "#95D5B2", b: "#1B4332", c: "#D8F3DC", ink: "#ffffff" },
    finish: "soft",
    lid: "gold",
    icon: "leaf",
  },
  {
    id: "sunset",
    name: "Sunset",
    pal: { base: "#FF7A3D", a: "#FFD166", b: "#7B2CBF", c: "#EF476F", ink: "#ffffff" },
    finish: "gloss",
    lid: "gold",
    icon: "spark",
  },
  {
    id: "circuit",
    name: "Circuit",
    pal: { base: "#0B1F3A", a: "#2F7BE5", b: "#12355B", c: "#7FDBFF", ink: "#ffffff" },
    finish: "soft",
    lid: "black",
    icon: "phone",
  },
  {
    id: "confetti",
    name: "Confetti",
    pal: { base: "#FFF4E0", a: "#EF476F", b: "#118AB2", c: "#FFD166", ink: "#1C1D22" },
    finish: "gloss",
    lid: "silver",
    icon: "star",
  },
  {
    id: "midnight",
    name: "Midnight",
    pal: { base: "#16161A", a: "#2A2A31", b: "#0E0E11", c: "#C9CCD3", ink: "#ffffff" },
    finish: "soft",
    lid: "black",
    icon: "bolt",
  },
]

export type FlavourChoice = PatternId | "solid"

export function flavourOf(id: FlavourChoice): Flavour | null {
  return FLAVOURS.find((f) => f.id === id) ?? null
}

export type TabFinish = "color" | "metal"
export type IconGround = "light" | "dark" | "color"
export type IconFinish = "gloss" | "matte"

export const LIMITS = { text: 24, lidText: 32, bottomText: 24 } as const

export interface CanState {
  color: string
  icon: IconId
  text: string
  lidText: string
  bottomText: string
  tab: TabFinish
  lid: LidId
  ground: IconGround
  finish: IconFinish
  flavour: FlavourChoice
  labelFinish: LabelFinish
  spin: boolean
  serial: number
}

export const DEFAULT_STATE: CanState = {
  color: "#E8442E",
  icon: "spark",
  text: "POPCAN",
  lidText: "PLEASE RECYCLE",
  bottomText: "BEST BEFORE 12 2027",
  tab: "color",
  lid: "silver",
  ground: "light",
  finish: "gloss",
  flavour: "ember",
  labelFinish: "soft",
  spin: true,
  serial: 7,
}

export function chooseFlavour(state: CanState, id: FlavourChoice): CanState {
  const f = flavourOf(id)
  if (!f) return { ...state, flavour: "solid" }
  return { ...state, flavour: f.id, color: f.pal.base, lid: f.lid, icon: f.icon, labelFinish: f.finish }
}

export function chooseColor(state: CanState, hex: string): CanState {
  return { ...state, color: hex, flavour: "solid" }
}

export type DirtyParts = { print: boolean; lid: boolean; bottom: boolean; tab: boolean; wear: boolean }

export function changedParts(prev: CanState, next: CanState): DirtyParts {
  const wear = prev.serial !== next.serial
  return {
    print:
      wear ||
      prev.flavour !== next.flavour ||
      prev.color !== next.color ||
      prev.text !== next.text ||
      prev.lidText !== next.lidText ||
      prev.icon !== next.icon ||
      prev.lid !== next.lid,
    lid: wear || prev.lidText !== next.lidText || prev.lid !== next.lid,
    bottom: prev.bottomText !== next.bottomText || prev.lid !== next.lid,
    tab: prev.icon !== next.icon,
    wear,
  }
}

const clip = (text: unknown, max: number): string =>
  Array.from(typeof text === "string" ? text : "")
    .slice(0, max)
    .join("")

export const ICON_NAMES: Record<IconId, string> = {
  spark: "Spark",
  bolt: "Bolt",
  heart: "Heart",
  star: "Star",
  drop: "Drop",
  leaf: "Leaf",
  cloud: "Cloud",
  phone: "Phone",
  play: "Play",
}

export const CAN_FONTS = ["700 64px Unbounded", "600 64px Unbounded", "700 64px Inter", "600 64px Inter"] as const

export function clampState(state: CanState): CanState {
  const serial = Number.isFinite(state.serial) ? Math.min(99999, Math.max(1, Math.trunc(state.serial))) : 1
  return {
    ...state,
    text: clip(state.text, LIMITS.text),
    lidText: clip(state.lidText, LIMITS.lidText),
    bottomText: clip(state.bottomText, LIMITS.bottomText),
    serial,
  }
}
