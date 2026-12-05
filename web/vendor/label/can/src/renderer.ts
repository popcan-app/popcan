import * as THREE from "three"
import { OrbitControls } from "three/examples/jsm/controls/OrbitControls.js"
import { DEFAULT_STATE } from "./catalog"
import { mix, parseHex } from "./color"
import { VIEWS, type Frames } from "./scene"
import { createStage, type ViewSpec } from "./stage"
import { context2d, createSurface } from "./surface"
import { LID_SIZE, paintLid } from "./textures"

export type CanTextureSource = HTMLImageElement | ImageBitmap | HTMLCanvasElement | OffscreenCanvas | string

export type CanVariant = "three" | "side" | "lid"

export type CanErrorKind = "webgl" | "texture"

export interface CanColors {
  base: string
  ink?: string
  tab?: "metal" | (string & {})
  accent?: string
}

export interface CanRendererProps {
  canTexture?: CanTextureSource | null
  textureRevision?: number
  letteringTexture?: CanTextureSource | null
  colors: CanColors
  tabIcon?: string | null
  offsetU?: number
  variant?: CanVariant
  spin?: boolean
  reducedMotion?: boolean
  interactive?: boolean
}

export interface CanRendererOptions {
  onError?: (kind: CanErrorKind) => void
  frames?: Frames
}

export interface CanRenderer {
  update(props: CanRendererProps): void
  dispose(): void
}

export const CAN_VIEWS: Record<CanVariant, ViewSpec> = {
  three: { t: [0, 2.55, 0], d: 11.2, p: 1.2, a: 0.55 },
  side: { t: [0, 2.54, 0], d: 10.6, p: 1.45, a: 0 },
  lid: VIEWS.lid,
}

export const SPIN_RADIANS_PER_SECOND = 0.115

const SILVER = "#dfe2e6"
const DEFAULT_BASE = "#e8442e"
const URL_PROTOCOLS = new Set(["https:", "http:", "blob:", "data:"])

export interface ResolvedColors {
  base: string
  ink: string
  metal: string
  tab: { color: string; metal: boolean }
}

const hex = (value: unknown) => (typeof value === "string" && parseHex(value) ? value : null)

export function resolveColors(colors: Partial<CanColors> | null | undefined): ResolvedColors {
  const base = hex(colors?.base) ?? DEFAULT_BASE
  const accent = hex(colors?.accent)
  const metal = accent ? mix(SILVER, accent, 0.45) : SILVER
  const tab = colors?.tab === "metal" || colors?.tab === undefined ? null : hex(colors.tab)
  return {
    base,
    ink: hex(colors?.ink) ?? "#ffffff",
    metal,
    tab: tab ? { color: tab, metal: false } : { color: metal, metal: true },
  }
}

export function wrapOffset(offsetU: unknown): number {
  if (typeof offsetU !== "number" || !Number.isFinite(offsetU)) return 0
  const r = offsetU % 1
  return r < 0 ? r + 1 : r
}

export function textureUrlAllowed(url: string, base: string): boolean {
  if (url.length === 0 || url.length > 8_388_608) return false
  try {
    const parsed = new URL(url, base)
    if (!URL_PROTOCOLS.has(parsed.protocol)) return false
    return parsed.protocol !== "data:" || url.startsWith("data:image/")
  } catch {
    return false
  }
}

export type TextureChange = "none" | "replace" | "refresh"

export function textureChange(
  source: CanTextureSource | null,
  revision: number | undefined,
  next: CanTextureSource | null,
  nextRevision: number | undefined,
): TextureChange {
  if (next !== source) return "replace"
  if (next === null || typeof next === "string" || revision === nextRevision) return "none"
  return "refresh"
}

export function variantOf(variant: unknown): CanVariant {
  return variant === "side" || variant === "lid" ? variant : "three"
}

function paintSolid(canvas: HTMLCanvasElement, color: string) {
  const ctx = context2d(canvas)
  const g = ctx.createLinearGradient(0, 0, 0, canvas.height)
  g.addColorStop(0, mix(color, "#000000", 0.18))
  g.addColorStop(0.18, color)
  g.addColorStop(0.85, color)
  g.addColorStop(1, mix(color, "#000000", 0.25))
  ctx.fillStyle = g
  ctx.fillRect(0, 0, canvas.width, canvas.height)
}

const isBitmap = (source: unknown) => typeof ImageBitmap !== "undefined" && source instanceof ImageBitmap

export function createCanRenderer(
  canvas: HTMLCanvasElement,
  initial: CanRendererProps,
  options: CanRendererOptions = {},
): CanRenderer {
  const stage = createStage(canvas, globalThis.devicePixelRatio)
  const { renderer, camera } = stage
  const printMat = stage.materials.print
  const lidMat = stage.materials.lid
  const frames: Frames = options.frames ?? {
    request: (cb) => requestAnimationFrame(cb),
    cancel: (handle) => cancelAnimationFrame(handle),
  }
  let disposed = false
  let props: CanRendererProps = initial
  let source: CanTextureSource | null = null
  let revision: number | undefined
  let printTex: THREE.Texture | null = null
  let loadToken = 0
  let pending: HTMLImageElement | null = null
  let iconPath: string | null | undefined
  let base = ""
  let placed: CanVariant | null = null

  printMat.roughness = 0.32
  printMat.metalness = 0.45
  printMat.clearcoat = 0.6
  printMat.clearcoatRoughness = 0.18

  const solidCanvas = createSurface(4, 256)
  const solidTex = new THREE.CanvasTexture(solidCanvas)
  solidTex.encoding = THREE.sRGBEncoding
  solidTex.wrapS = THREE.RepeatWrapping

  const lidCanvas = createSurface(LID_SIZE, LID_SIZE)
  const bumpCanvas = createSurface(LID_SIZE, LID_SIZE)
  paintLid(lidCanvas, bumpCanvas, { ...DEFAULT_STATE, lidText: "" })
  const lidTex = new THREE.CanvasTexture(lidCanvas)
  lidTex.encoding = THREE.sRGBEncoding
  const bumpTex = new THREE.CanvasTexture(bumpCanvas)
  lidMat.map = lidTex
  lidMat.bumpMap = bumpTex

  let controls: OrbitControls | null = null
  let handle: number | null = null
  let last = 0

  const spinning = () => props.spin === true && props.reducedMotion !== true
  const looping = () => controls !== null || spinning()
  const frame = (now: number) => {
    handle = null
    if (disposed) return
    if (spinning() && last) stage.can.rotation.y += ((now - last) / 1000) * SPIN_RADIANS_PER_SECOND
    last = looping() ? now : 0
    controls?.update()
    stage.render()
    if (looping()) handle = frames.request(frame)
  }
  const invalidate = () => {
    if (!disposed && handle === null) handle = frames.request(frame)
  }

  const applyOffset = () => {
    const tex = printTex ?? solidTex
    tex.offset.x = wrapOffset(props.offsetU)
  }

  const showSource = (next: TexImageSource | OffscreenCanvas) => {
    printTex?.dispose()
    const tex = new THREE.Texture(next)
    tex.encoding = THREE.sRGBEncoding
    tex.wrapS = THREE.RepeatWrapping
    tex.anisotropy = renderer.capabilities.getMaxAnisotropy()
    if (isBitmap(next)) {
      tex.flipY = false
      tex.repeat.y = -1
      tex.offset.y = 1
    }
    tex.needsUpdate = true
    printTex = tex
    printMat.map = tex
    printMat.needsUpdate = true
    applyOffset()
    invalidate()
  }

  const showSolid = () => {
    printTex?.dispose()
    printTex = null
    printMat.map = solidTex
    printMat.needsUpdate = true
    applyOffset()
  }

  const setTexture = (next: CanTextureSource | null | undefined, nextRevision: number | undefined) => {
    const value = next ?? null
    const change = textureChange(source, revision, value, nextRevision)
    revision = nextRevision
    if (change === "refresh" && printTex) {
      printTex.needsUpdate = true
      invalidate()
    }
    if (change !== "replace") return
    source = value
    const token = ++loadToken
    pending?.removeAttribute("src")
    pending = null
    showSolid()
    if (value === null) return
    if (typeof value !== "string") {
      showSource(value)
      return
    }
    if (typeof Image === "undefined" || !textureUrlAllowed(value, document.baseURI)) {
      options.onError?.("texture")
      return
    }
    const img = new Image()
    img.crossOrigin = "anonymous"
    img.decoding = "async"
    img.addEventListener("load", () => {
      if (token !== loadToken || disposed) return
      pending = null
      showSource(img)
    })
    img.addEventListener("error", () => {
      if (token === loadToken && !disposed) options.onError?.("texture")
    })
    pending = img
    img.src = value
  }

  const setInteractive = (on: boolean) => {
    if (on && !controls) {
      controls = new OrbitControls(camera, renderer.domElement)
      controls.enableDamping = true
      controls.enablePan = false
      controls.minDistance = 1.4
      controls.maxDistance = 20
    } else if (!on && controls) {
      controls.dispose()
      controls = null
    }
  }

  const apply = (next: CanRendererProps) => {
    props = next
    const colors = resolveColors(next.colors)
    stage.setMetal(colors.metal)
    stage.setTabFinish(colors.tab.color, colors.tab.metal)
    if (colors.base !== base) {
      base = colors.base
      paintSolid(solidCanvas, base)
      solidTex.needsUpdate = true
    }
    setTexture(next.canTexture, next.textureRevision)
    applyOffset()
    const nextIcon = typeof next.tabIcon === "string" ? next.tabIcon : null
    if (nextIcon !== iconPath) {
      iconPath = nextIcon
      stage.setTab(nextIcon)
    }
    const wasInteractive = controls !== null
    setInteractive(next.interactive === true)
    const variant = variantOf(next.variant)
    if (variant !== placed || wasInteractive !== (controls !== null)) {
      placed = variant
      stage.place(CAN_VIEWS[variant], controls?.target)
      controls?.update()
    }
    invalidate()
  }

  const resize = () => {
    stage.resize(canvas.clientWidth, canvas.clientHeight)
    invalidate()
  }
  const ro = typeof ResizeObserver === "undefined" ? null : new ResizeObserver(resize)
  ro?.observe(canvas)
  resize()
  apply(initial)

  return {
    update: (next) => {
      if (!disposed) apply(next)
    },
    dispose: () => {
      if (disposed) return
      disposed = true
      loadToken++
      pending?.removeAttribute("src")
      pending = null
      if (handle !== null) frames.cancel(handle)
      handle = null
      ro?.disconnect()
      controls?.dispose()
      printTex?.dispose()
      for (const tex of [solidTex, lidTex, bumpTex]) tex.dispose()
      stage.dispose()
    },
  }
}
