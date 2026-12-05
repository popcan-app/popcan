export type Rgb = [number, number, number]

export function rgbOf(hex: string): Rgb {
  const h = hex.replace("#", "")
  const full =
    h.length === 3
      ? h
          .split("")
          .map((c) => c + c)
          .join("")
      : h.slice(0, 6)
  const n = Number.parseInt(full, 16)
  if (!/^[0-9a-fA-F]{6}$/.test(full) || Number.isNaN(n)) return [0, 0, 0]
  return [(n >> 16) & 255, (n >> 8) & 255, n & 255]
}

export function lum(hex: string): number {
  const [r, g, b] = rgbOf(hex)
  return (0.2126 * r + 0.7152 * g + 0.0722 * b) / 255
}

export function mix(a: string, b: string, t: number): string {
  const A = rgbOf(a)
  const B = rgbOf(b)
  return (
    "#" +
    A.map((v, i) =>
      Math.round(v + ((B[i] ?? 0) - v) * t)
        .toString(16)
        .padStart(2, "0"),
    ).join("")
  )
}

export function rgba(hex: string, alpha: number): string {
  const [r, g, b] = rgbOf(hex)
  return `rgba(${r},${g},${b},${alpha})`
}

export function parseHex(hex: string): Rgb | null {
  if (hex.length !== 4 && hex.length !== 7) return null
  if (hex.charCodeAt(0) !== 35) return null
  for (let i = 1; i < hex.length; i++) {
    const c = hex.charCodeAt(i)
    if (!((c >= 48 && c <= 57) || (c >= 97 && c <= 102) || (c >= 65 && c <= 70))) return null
  }
  return rgbOf(hex)
}
