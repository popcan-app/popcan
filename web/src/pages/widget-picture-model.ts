import type { HomeWidget } from "../api/api.gen"

export type PicturePhone = "android" | "ios"
export type PictureSize = "s" | "m" | "l"
export type PictureTheme = "light" | "dark"

export interface PictureLook {
  phone: PicturePhone
  size: PictureSize
  theme: PictureTheme
  scale: number
}

export const PICTURE_SIZES: readonly PictureSize[] = ["s", "m", "l"]
export const PICTURE_SCALES = [1, 2, 3, 4] as const

export function firstLook(w: Pick<HomeWidget, "size">): PictureLook {
  return { phone: "android", size: w.size === "w" ? "m" : w.size, theme: "light", scale: 3 }
}

export function storedId(w: Pick<HomeWidget, "id" | "source">): string {
  return w.id.slice(w.source.length + 1)
}

export function pictureAddress(origin: string, id: string, look: PictureLook, key: string): string {
  const q = new URLSearchParams({
    platform: look.phone,
    size: look.size,
    theme: look.theme,
    scale: String(look.scale),
    key,
  })
  return `${origin}/api/v1/widgets/${encodeURIComponent(id)}/render.png?${q}`
}
