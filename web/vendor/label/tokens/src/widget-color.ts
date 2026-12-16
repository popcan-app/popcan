type Rgb = readonly [number, number, number]

export function channels(hex: string): Rgb {
  return [1, 3, 5].map((i) => Number.parseInt(hex.slice(i, i + 2), 16)) as unknown as Rgb
}

const linear = (v: number) => (v <= 0.04045 ? v / 12.92 : ((v + 0.055) / 1.055) ** 2.4)
const gamma = (v: number) => (v <= 0.0031308 ? v * 12.92 : 1.055 * v ** (1 / 2.4) - 0.055)

function light(rgb: Rgb): number {
  const [r, g, b] = rgb.map((v) => linear(v / 255)) as unknown as Rgb
  return 0.2126 * r + 0.7152 * g + 0.0722 * b
}

export function ratio(a: Rgb, b: Rgb): number {
  const [x, y] = [light(a), light(b)]
  return (Math.max(x, y) + 0.05) / (Math.min(x, y) + 0.05)
}

export function hexOf(rgb: Rgb): string {
  return `#${rgb
    .map((v) =>
      Math.round(Math.max(0, Math.min(255, v)))
        .toString(16)
        .padStart(2, "0"),
    )
    .join("")}`
}

export const isBright = (hex: string) => light(channels(hex)) > 0.18

export function readable(hex: string, grounds: readonly string[], min = 4.6): string {
  const on = grounds.map(channels)
  const to = isBright(grounds[0] ?? "#000000") ? 0 : 255
  let c = channels(hex)
  for (let i = 0; i < 80 && on.some((g) => ratio(c, g) < min); i += 1) {
    c = c.map((v) => v + (to - v) * 0.06) as unknown as Rgb
  }
  return on.some((g) => ratio(channels(hexOf(c)), g) < min) ? hexOf([to, to, to]) : hexOf(c)
}

function toLab(hex: string): Rgb {
  const [r, g, b] = channels(hex).map((v) => linear(v / 255)) as unknown as Rgb
  const l = Math.cbrt(0.4122 * r + 0.5363 * g + 0.0514 * b)
  const m = Math.cbrt(0.2119 * r + 0.6807 * g + 0.1074 * b)
  const s = Math.cbrt(0.0883 * r + 0.2817 * g + 0.63 * b)
  return [
    0.2105 * l + 0.7936 * m - 0.0041 * s,
    1.978 * l - 2.4286 * m + 0.4506 * s,
    0.0259 * l + 0.7828 * m - 0.8087 * s,
  ]
}

function fromLab([L, a, b]: Rgb): string {
  const l = (L + 0.3963 * a + 0.2158 * b) ** 3
  const m = (L - 0.1056 * a - 0.0639 * b) ** 3
  const s = (L - 0.0895 * a - 1.2915 * b) ** 3
  const rgb: Rgb = [
    4.0768 * l - 3.3077 * m + 0.2309 * s,
    -1.2684 * l + 2.6098 * m - 0.3413 * s,
    -0.0042 * l - 0.7035 * m + 1.7076 * s,
  ]
  return hexOf(rgb.map((v) => gamma(Math.max(0, Math.min(1, v))) * 255) as unknown as Rgb)
}

export const lightness = (hex: string) => toLab(hex)[0]

export function shade(hex: string, factor: number, chroma = 1): string {
  const [L, a, b] = toLab(hex)
  return fromLab([L * factor, a * chroma, b * chroma])
}

export function tint(hex: string, L: number, maxChroma: number): string {
  const [, a, b] = toLab(hex)
  const c = Math.min(Math.hypot(a, b), maxChroma)
  const hue = Math.atan2(b, a) * 57.2958
  const t = (L < 0.6 && hue > 90 && hue < 110 ? hue - 22 : hue) / 57.2958
  return fromLab([L, Math.cos(t) * c, Math.sin(t) * c])
}

export function lift(hex: string, L: number): string {
  const [l, a, b] = toLab(hex)
  const f = l < L ? 0.82 : 0.95
  return fromLab([Math.max(l * 0.96, L), a * f, b * f])
}

export function mix(under: string, over: string, alpha: number): string {
  const [a, b] = [channels(under), channels(over)]
  return hexOf(a.map((v, i) => v * (1 - alpha) + (b[i] ?? 0) * alpha) as unknown as Rgb)
}
