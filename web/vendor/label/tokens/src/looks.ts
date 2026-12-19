export type LookScheme = "light" | "dark"

export interface Look {
  id: string
  name: string
  scheme: LookScheme
}

export const looks = [
  { id: "milk", name: "Milk", scheme: "light" },
  { id: "ink", name: "Ink", scheme: "dark" },
  { id: "cola", name: "Cola", scheme: "dark" },
  { id: "lime", name: "Lime", scheme: "light" },
  { id: "cherry", name: "Cherry", scheme: "light" },
  { id: "tonic", name: "Tonic", scheme: "light" },
  { id: "grape", name: "Grape", scheme: "dark" },
  { id: "contrast", name: "Contrast", scheme: "light" },
] as const satisfies readonly Look[]

export type LookId = (typeof looks)[number]["id"]

export const defaultLook = { light: "milk", dark: "ink" } as const satisfies Record<LookScheme, LookId>

export function findLook(id: string): Look | undefined {
  return looks.find((look) => look.id === id)
}

export function lookAttributes(id: LookId): { "data-look": LookId; "data-scheme": LookScheme } {
  const look = findLook(id) ?? looks[0]
  return { "data-look": id, "data-scheme": look.scheme }
}

export function applyLook(element: HTMLElement, id: LookId): void {
  for (const [name, value] of Object.entries(lookAttributes(id))) element.setAttribute(name, value)
}

export const densities = ["compact", "comfortable", "large"] as const

export type Density = (typeof densities)[number]

export const contrastModes = ["auto", "more", "normal"] as const

export type ContrastMode = (typeof contrastModes)[number]

export const transparencyModes = ["auto", "reduce"] as const

export type TransparencyMode = (typeof transparencyModes)[number]

export interface Appearance {
  density?: Density
  contrast?: ContrastMode
  transparency?: TransparencyMode
}

export function appearanceAttributes({
  density = "comfortable",
  contrast = "auto",
  transparency = "auto",
}: Appearance): Record<"data-density" | "data-contrast" | "data-transparency", string | undefined> {
  return {
    "data-density": density === "comfortable" ? undefined : density,
    "data-contrast": contrast === "auto" ? undefined : contrast,
    "data-transparency": transparency === "auto" ? undefined : transparency,
  }
}

export function applyAppearance(element: HTMLElement, appearance: Appearance): void {
  for (const [name, value] of Object.entries(appearanceAttributes(appearance))) {
    if (value === undefined) element.removeAttribute(name)
    else element.setAttribute(name, value)
  }
}
