export const duration = {
  instant: 0.08,
  fast: 0.14,
  base: 0.18,
  slow: 0.28,
} as const

export const spring = {
  ui: { type: "spring", stiffness: 420, damping: 38, mass: 1 },
  press: { type: "spring", stiffness: 560, damping: 32, mass: 1 },
  indicator: { type: "spring", stiffness: 520, damping: 40, mass: 1 },
  enter: { type: "spring", stiffness: 300, damping: 30, mass: 1 },
  pop: { type: "spring", stiffness: 520, damping: 22, mass: 1 },
} as const

export const ease = {
  exit: [0.4, 0, 1, 1],
  enter: [0, 0, 0.2, 1],
} as const

export const press = {
  tilt: 3,
  scale: 0.96,
  lift: 1,
  hoverLift: 1,
} as const

export function stagger(index: number, count: number): number {
  const step = Math.min(0.03, 0.15 / Math.max(1, count))
  return index * step
}
