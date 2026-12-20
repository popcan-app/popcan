import { MAX_PICTURE } from "../api/page-capture"

/** The longest side of a picture the server keeps, as assets.MaxSide. */
export const MAX_SIDE = 4096

const kept = new Set(["image/jpeg", "image/png", "image/gif", "image/webp"])
const qualities = [0.9, 0.8, 0.7, 0.6]

export interface Pixels {
  readonly width: number
  readonly height: number
  close?: () => void
}

export interface PictureTools<P extends Pixels> {
  decode: (file: Blob) => Promise<P | undefined>
  encode: (pixels: P, width: number, height: number, quality: number) => Promise<Blob | undefined>
}

/** The size of a picture scaled down so that neither side is over max, in whole pixels. */
export function fitWithin(width: number, height: number, max = MAX_SIDE): { width: number; height: number } {
  const scale = Math.min(1, max / Math.max(width, height, 1))
  return { width: Math.max(1, Math.round(width * scale)), height: Math.max(1, Math.round(height * scale)) }
}

async function canvasBlob(
  pixels: CanvasImageSource,
  width: number,
  height: number,
  quality: number,
): Promise<Blob | undefined> {
  if (typeof OffscreenCanvas !== "undefined") {
    const canvas = new OffscreenCanvas(width, height)
    const g = canvas.getContext("2d")
    if (!g) return undefined
    g.drawImage(pixels, 0, 0, width, height)
    return canvas.convertToBlob({ type: "image/jpeg", quality })
  }
  const canvas = document.createElement("canvas")
  canvas.width = width
  canvas.height = height
  const g = canvas.getContext("2d")
  if (!g) return undefined
  g.drawImage(pixels, 0, 0, width, height)
  return new Promise((resolve) => canvas.toBlob((b) => resolve(b ?? undefined), "image/jpeg", quality))
}

const browserTools: PictureTools<ImageBitmap> = {
  decode: async (file) => {
    try {
      return await createImageBitmap(file)
    } catch {
      return undefined
    }
  },
  encode: canvasBlob,
}

/**
 * A picture the server keeps: one it takes as it is, or the same drawn again as a JPEG with no side over MAX_SIDE and
 * no more than maxBytes. A picture the browser cannot read goes as it is, and the server says why it is refused.
 */
export async function shrinkPicture<P extends Pixels>(
  file: Blob,
  tools: PictureTools<P>,
  maxBytes = MAX_PICTURE,
): Promise<Blob> {
  const pixels = await tools.decode(file)
  if (!pixels) return file
  try {
    if (pixels.width <= MAX_SIDE && pixels.height <= MAX_SIDE && file.size <= maxBytes && kept.has(file.type))
      return file
    const { width, height } = fitWithin(pixels.width, pixels.height)
    for (const quality of qualities) {
      const out = await tools.encode(pixels, width, height, quality)
      if (!out) return file
      if (out.size <= maxBytes) return out
    }
    return file
  } finally {
    pixels.close?.()
  }
}

/** shrinkPicture with the browser's own decoder and canvas. */
export const shrinkForUpload = (file: Blob): Promise<Blob> => shrinkPicture(file, browserTools)
