export interface WeatherPlace {
  name: string
  at: string
}

const MAX_NAME = 60

function rounded(value: number, most: number): string | undefined {
  return Number.isFinite(value) && Math.abs(value) <= most ? String(Math.round(value * 100) / 100 || 0) : undefined
}

/** Coordinates as they are stored: two decimals are about a kilometre, and nothing finer leaves this page. */
export function positionOf(latitude: number, longitude: number): string | undefined {
  const lat = rounded(latitude, 90)
  const lon = rounded(longitude, 180)
  return lat === undefined || lon === undefined ? undefined : `${lat},${lon}`
}

/** Reads what the owner typed, such as 48.2082, 16.3738. */
export function readPosition(text: string): string | undefined {
  const m = /^\s*(-?\d{1,3}(?:\.\d{1,12})?)\s*[,;\s]\s*(-?\d{1,3}(?:\.\d{1,12})?)\s*$/.exec(text)
  return m ? positionOf(Number(m[1]), Number(m[2])) : undefined
}

export function placeOf(name: string, position: string): WeatherPlace | undefined {
  const at = readPosition(position)
  const line = name.trim().replaceAll(/\s+/g, " ").slice(0, MAX_NAME).trim()
  return at && line ? { name: line, at } : undefined
}
