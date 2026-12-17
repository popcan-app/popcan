import { channels, isBright, lift, lightness, mix, ratio, readable, shade, tint } from "./widget-color"

interface Source {
  base: string
  panel: string
  mid: string
  ink: string
  soft: string
  pill: string
  on: string
  accent: string
  deep?: boolean
}

const sources = {
  rust: {
    base: "#a63a20",
    panel: "#832a13",
    mid: "#b95637",
    ink: "#ffffff",
    soft: "#ffddcb",
    pill: "#ffddcb",
    on: "#4a1404",
    accent: "#ffc9a8",
  },
  blue: {
    base: "#343abf",
    panel: "#272c9a",
    mid: "#5c63db",
    ink: "#ffffff",
    soft: "#dfe2ff",
    pill: "#ffffff",
    on: "#272c9a",
    accent: "#ffc15e",
  },
  yellow: {
    base: "#fbe36a",
    panel: "#f1cf45",
    mid: "#e0b92a",
    ink: "#3b2c05",
    soft: "#6b5412",
    pill: "#3b2c05",
    on: "#fff3b4",
    accent: "#e2632b",
  },
  lavender: {
    base: "#d6c6fb",
    panel: "#c3aef7",
    mid: "#ac92f0",
    ink: "#24106b",
    soft: "#4c3592",
    pill: "#35148c",
    on: "#ffffff",
    accent: "#4e22be",
  },
  green: {
    base: "#1c5a40",
    panel: "#12422d",
    mid: "#357759",
    ink: "#ffffff",
    soft: "#d3edc6",
    pill: "#ddf5c9",
    on: "#12422d",
    accent: "#b6e67a",
  },
  black: {
    base: "#141414",
    panel: "#2b2b2a",
    mid: "#484845",
    ink: "#f3f3ec",
    soft: "#b9b9b0",
    pill: "#c8f53c",
    on: "#141414",
    accent: "#c8f53c",
  },
  paper: {
    base: "#f6f0df",
    panel: "#e9dfc4",
    mid: "#d3c39c",
    ink: "#2b2418",
    soft: "#6a5e45",
    pill: "#2b2418",
    on: "#f6f0df",
    accent: "#cf5b35",
  },
  night: {
    base: "#141b45",
    panel: "#0d1230",
    mid: "#2f3a78",
    ink: "#f3e8c8",
    soft: "#b9beeb",
    pill: "#f3e8c8",
    on: "#141b45",
    accent: "#f3e8c8",
  },
  sky: {
    base: "#d9eaff",
    panel: "#bfdbfd",
    mid: "#a3c8f8",
    ink: "#0c2f7a",
    soft: "#365591",
    pill: "#245fd6",
    on: "#ffffff",
    accent: "#245fd6",
  },
  berry: {
    base: "#af1f4c",
    panel: "#8c183d",
    mid: "#c5436b",
    ink: "#ffffff",
    soft: "#ffe3dc",
    pill: "#ffe3dc",
    on: "#5c0b26",
    accent: "#ffb38a",
  },
  rain: {
    base: "#a9c0d3",
    panel: "#3f586e",
    mid: "#7f9db6",
    ink: "#12283a",
    soft: "#2c465c",
    pill: "#12283a",
    on: "#ffffff",
    accent: "#9c3b12",
    deep: true,
  },
  sunny: {
    base: "#ffd98a",
    panel: "#f7c263",
    mid: "#e8a840",
    ink: "#40240a",
    soft: "#6b4415",
    pill: "#40240a",
    on: "#ffe9bf",
    accent: "#b23c14",
  },
  ice: {
    base: "#ddeaf3",
    panel: "#c6d9e7",
    mid: "#a4c0d6",
    ink: "#17304a",
    soft: "#3d5872",
    pill: "#17304a",
    on: "#ffffff",
    accent: "#b83e16",
  },
  peach: {
    base: "#ffc9ae",
    panel: "#ffb594",
    mid: "#f39a76",
    ink: "#4a1a0a",
    soft: "#6f3019",
    pill: "#4a1a0a",
    on: "#ffe4d6",
    accent: "#a3300f",
  },
  mint: {
    base: "#bfe8d2",
    panel: "#a6dcc0",
    mid: "#80c5a1",
    ink: "#0b3b2a",
    soft: "#22533f",
    pill: "#0b3b2a",
    on: "#d9f5e6",
    accent: "#0b6142",
  },
  teal: {
    base: "#0f5e66",
    panel: "#0a474e",
    mid: "#2a7780",
    ink: "#ffffff",
    soft: "#cdebec",
    pill: "#cff3f0",
    on: "#0a474e",
    accent: "#ffc870",
  },
  plum: {
    base: "#5a2a6e",
    panel: "#441d55",
    mid: "#7c4893",
    ink: "#ffffff",
    soft: "#f0daf7",
    pill: "#f6defb",
    on: "#441d55",
    accent: "#ffb0c8",
  },
  sand: {
    base: "#ead9bc",
    panel: "#ddc9a5",
    mid: "#c7ad82",
    ink: "#35260f",
    soft: "#5b4727",
    pill: "#35260f",
    on: "#f7ecd8",
    accent: "#96380f",
  },
  rose: {
    base: "#ffd3dc",
    panel: "#fdbecb",
    mid: "#f09db0",
    ink: "#5a0f26",
    soft: "#7a2c43",
    pill: "#a81e48",
    on: "#ffffff",
    accent: "#a81e48",
  },
  white: {
    base: "#ffffff",
    panel: "#f1efe8",
    mid: "#d9d5c9",
    ink: "#1c1a17",
    soft: "#5f5a52",
    pill: "#1c1a17",
    on: "#ffffff",
    accent: "#c6471f",
  },
  snow: {
    base: "#cfe0ec",
    panel: "#ffffff",
    mid: "#a4c0d6",
    ink: "#17304a",
    soft: "#34506b",
    pill: "#17304a",
    on: "#ffffff",
    accent: "#b83e16",
  },
  sea: {
    base: "#ffe0c2",
    panel: "#2a5672",
    mid: "#e5b98f",
    ink: "#1d3a50",
    soft: "#4a5560",
    pill: "#1d3a50",
    on: "#ffffff",
    accent: "#a8380f",
    deep: true,
  },
  kraft: {
    base: "#ddb07a",
    panel: "#cf9f65",
    mid: "#bc8a4e",
    ink: "#2e1b08",
    soft: "#523615",
    pill: "#2e1b08",
    on: "#fbe9cf",
    accent: "#9c2f10",
  },
  lime: {
    base: "#e2f24b",
    panel: "#cdde31",
    mid: "#baca25",
    ink: "#1b1e0a",
    soft: "#525b0f",
    pill: "#1b1e0a",
    on: "#e2f24b",
    accent: "#1b1e0a",
  },
} as const satisfies Record<string, Source>

export type WidgetPaletteName = keyof typeof sources

export const widgetPaletteNames = Object.keys(sources) as WidgetPaletteName[]

export const widgetInkRoles = ["ink", "soft", "mid", "pill", "on", "accent", "say"] as const
export type WidgetInkRole = (typeof widgetInkRoles)[number]

export type WidgetInks = Record<WidgetInkRole, string>

export interface WidgetScheme extends WidgetInks {
  base: string
  panel: string
  haze: string
  cloud: string
  onPanel: WidgetInks
}

export interface WidgetPalette {
  light: WidgetScheme
  dark: WidgetScheme
}

const deepInks: WidgetInks = {
  ink: "#ffffff",
  soft: "#d9e6f0",
  mid: "#587590",
  pill: "#ffffff",
  on: "#12283a",
  accent: "#ffc15e",
  say: "#ffc15e",
}

/** The cloud text sits on in a weather scene: pale by day, the panel on a dark card. */
function cloudOver(k: Source, say: string): string {
  if (!isBright(k.base)) return k.panel
  let cloud = "#d3e0ea"
  for (let i = 0; i < 20 && [k.ink, k.soft, say].some((c) => ratio(channels(c), channels(cloud)) < 4.6); i += 1) {
    cloud = mix(cloud, "#ffffff", 0.2)
  }
  return cloud
}

function scheme(k: Source): WidgetScheme {
  const say = readable(k.accent, k.deep ? [k.base] : [k.base, k.panel])
  const inks: WidgetInks = { ink: k.ink, soft: k.soft, mid: k.mid, pill: k.pill, on: k.on, accent: k.accent, say }
  return {
    ...inks,
    base: k.base,
    panel: k.panel,
    haze: shade(k.base, 0.988),
    cloud: cloudOver(k, say),
    onPanel: k.deep ? deepInks : inks,
  }
}

const charcoal: Partial<Record<WidgetPaletteName, readonly [string, string, string]>> = {
  yellow: ["#24221b", "#353228", "#6e6230"],
  lime: ["#22241a", "#33362a", "#5c6136"],
  white: ["#252525", "#373737", "#585858"],
  paper: ["#262522", "#383632", "#5e5b53"],
}

function dark(k: Source, name?: WidgetPaletteName): Source {
  if (!isBright(k.base)) return k
  const ash = name && charcoal[name]
  if (ash) {
    const [base, panel, mid] = ash
    return {
      base,
      panel,
      mid,
      ink: tint(k.base, 0.965, 0.03),
      soft: readable(tint(k.base, 0.82, 0.03), [base, panel]),
      pill: name === "white" ? "#f3f1ea" : tint(k.base, 0.9, 0.17),
      on: tint(k.ink, 0.22, 0.04),
      accent: lift(name === "lime" ? k.base : k.accent, 0.76),
    }
  }
  if (name === "sunny") {
    const base = "#8a3d0c"
    const panel = shade(base, 0.82)
    const soft = readable("#ffe2c2", [base, panel])
    return {
      base,
      panel,
      mid: shade(base, 1.22),
      ink: "#ffffff",
      soft,
      pill: "#ffe2b0",
      on: "#4a1e02",
      accent: "#ffc15e",
    }
  }
  const base = tint(k.base, 0.405, 0.075)
  const panel = tint(k.base, 0.335, 0.066)
  return {
    base,
    panel,
    mid: tint(k.base, 0.515, 0.08),
    ink: tint(k.base, 0.965, 0.03),
    soft: readable(tint(k.base, 0.86, 0.045), [base, panel]),
    pill: tint(k.base, 0.87, 0.09),
    on: tint(k.ink, 0.25, 0.06),
    accent: lift(k.accent, 0.76),
  }
}

export const widgetPalettes = Object.fromEntries(
  widgetPaletteNames.map((name) => [name, { light: scheme(sources[name]), dark: scheme(dark(sources[name], name)) }]),
) as Record<WidgetPaletteName, WidgetPalette>

const colorRe = /^#[0-9a-f]{6}$/i

export const isWidgetColor = (value: string) => colorRe.test(value)

function own(color: string): Source {
  let base = color.toLowerCase()
  const bright = isBright(base)
  const pole = bright ? "#000000" : "#ffffff"
  for (let i = 0; i < 40 && ratio(channels(pole), channels(base)) < (bright ? 9 : 6.5); i += 1) {
    base = mix(base, bright ? "#ffffff" : "#000000", 0.05)
  }
  const panel = shade(base, bright ? 0.94 : 0.82)
  const mid = shade(base, bright ? 0.86 : 1.16)
  const grounds = [base, panel]
  const ink = readable(tint(base, bright ? 0.28 : 0.97, 0.07), [...grounds, mid], 5)
  const pill = bright ? ink : tint(base, 0.93, 0.05)
  return {
    base,
    panel,
    mid,
    ink,
    soft: readable(tint(base, bright ? 0.42 : 0.88, 0.06), grounds),
    pill,
    on: readable(tint(base, bright ? 0.97 : 0.3, 0.05), [pill]),
    accent: readable(bright ? tint(base, 0.5, 0.16) : "#ffc15e", grounds, 3),
  }
}

/** A palette from one colour the owner picked. The colour moves only as far as readable text needs. */
export function widgetPaletteFrom(color: string): WidgetPalette | undefined {
  if (!isWidgetColor(color)) return undefined
  const source = own(color)
  return { light: scheme(source), dark: scheme(dark(source)) }
}

export const widgetArtColors = {
  sun: "#f28c28",
  heat: "#e8743b",
  glow: "#ffb84d",
  drop: "#2f6ea5",
  foam: "#f4f9fc",
  cloud: "#d3e0ea",
  bolt: "#ffc93c",
  snow: "#ffffff",
  tape: "#ebcb9b",
  seam: "#b07e45",
  sticker: "#fffdf8",
  "sticker-ink": "#2a1a0a",
  "sticker-soft": "#6b5640",
  stamp: "#b5301b",
} as const

export type WidgetArtColor = keyof typeof widgetArtColors

export const dimArt = (hex: string) => shade(hex, 0.9, 0.95)

/** Follows the nearest data-scheme without naming it. */
export const bothSchemes = (light: string, night: string) =>
  light === night ? light : `var(--wf-light, ${light}) var(--wf-dark, ${night})`

function properties(palette: WidgetPalette): [string, string][] {
  const { light: day, dark: night } = palette
  const both = (get: (s: WidgetScheme) => string) => bothSchemes(get(day), get(night))
  return [
    ["--wf-base", both((s) => s.base)],
    ["--wf-panel", both((s) => s.panel)],
    ["--wf-haze", both((s) => s.haze)],
    ["--wf-cloud", both((s) => s.cloud)],
    ...widgetInkRoles.map((role): [string, string] => [`--wf-${role}`, both((s) => s[role])]),
    ...widgetInkRoles.map((role): [string, string] => [`--wf-p-${role}`, both((s) => s.onPanel[role])]),
  ]
}

export const widgetPaletteStyle = (palette: WidgetPalette): Record<string, string> =>
  Object.fromEntries(properties(palette))

export interface WidgetPhotoTones {
  light: string
  dark: string
  average: string
}

/** A photo nobody has measured: it may be anything from black to white. */
export const widgetPhotoUnknown: WidgetPhotoTones = { light: "#ffffff", dark: "#000000", average: "#808080" }

export interface WidgetGlass extends WidgetInks {
  tint: string
  alpha: number
}

const glassInks = {
  dark: { ink: "#ffffff", soft: "#e6eaf0", pill: "#ffffff", on: "#1a1d22" },
  light: { ink: "#14171b", soft: "#3a4048", pill: "#14171b", on: "#ffffff" },
} as const

function density(glass: string, text: string, worst: string): number {
  for (let alpha = 0.28; alpha < 0.96; alpha += 0.04) {
    if (ratio(channels(text), channels(mix(worst, glass, alpha))) >= 5) return alpha
  }
  return 0.96
}

/** Glass tinted by the photo, exactly as dense as its brightest and darkest parts need. */
export function widgetGlass({ light, dark: low, average }: WidgetPhotoTones): WidgetGlass {
  const smoke = shade(average, Math.min(1, 0.3 / Math.max(0.12, lightness(average))), 0.8)
  const milk = shade(average, Math.min(1.6, 0.97 / Math.max(0.2, lightness(average))), 0.35)
  const [a, b] = [density(smoke, glassInks.dark.soft, light), density(milk, glassInks.light.soft, low)]
  const isDark = a <= b + 0.08
  const [glass, alpha, inks, worst] = isDark ? [smoke, a, glassInks.dark, light] : [milk, b, glassInks.light, low]
  const ground = mix(worst, glass, alpha)
  const accent = inks.ink
  return { ...inks, mid: mix(ground, inks.ink, 0.08), accent, say: accent, tint: glass, alpha }
}

export function widgetGlassStyle(glass: WidgetGlass): Record<string, string> {
  return {
    "--wf-g-tint": `color-mix(in srgb, ${glass.tint} ${Math.round(glass.alpha * 100)}%, transparent)`,
    ...Object.fromEntries(widgetInkRoles.map((role) => [`--wf-g-${role}`, glass[role]])),
  }
}

const rule = (selector: string, body: readonly (readonly [string, string])[]) =>
  `${selector} {\n${body.map(([name, value]) => `  ${name}: ${value};`).join("\n")}\n}`

export function widgetPaletteCss(): string {
  return `${[
    rule(":root,\n[data-scheme]", [
      ["--wf-light", "initial"],
      ["--wf-dark", ""],
    ]),
    rule('[data-scheme="dark"]', [
      ["--wf-light", ""],
      ["--wf-dark", "initial"],
    ]),
    rule("[data-widget-palette]", [
      ["--wf-photo", bothSchemes("1", "0.82")],
      ["--wf-code-paper", "#ffffff"],
      ["--wf-code-ink", "#000000"],
      ...Object.entries(widgetArtColors).map(([name, hex]): [string, string] => [
        `--wf-art-${name}`,
        bothSchemes(hex, dimArt(hex)),
      ]),
    ]),
    ...widgetPaletteNames.map((name) => rule(`[data-widget-palette="${name}"]`, properties(widgetPalettes[name]))),
  ].join("\n\n")}\n`
}
