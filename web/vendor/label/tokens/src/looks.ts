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
