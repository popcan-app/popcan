import { useEffect, useEffectEvent, useRef, useState, useSyncExternalStore, type ComponentProps } from "react"
import { createCanRenderer, type CanErrorKind, type CanRendererProps, type CanRenderer } from "./renderer"
import { WebGLUnavailableError } from "./stage"

export const CAN_DEFAULT_SIZE = 160
export const CAN_MAX_SIZE = 2048

export interface CanProps
  extends Omit<CanRendererProps, "reducedMotion">, Omit<ComponentProps<"div">, "children" | "role" | "onError"> {
  label: string
  size?: number
  onError?: (kind: CanErrorKind) => void
}

export function canSize(size: unknown): number {
  if (typeof size !== "number" || !Number.isFinite(size) || size <= 0) return CAN_DEFAULT_SIZE
  return Math.min(CAN_MAX_SIZE, Math.max(1, Math.round(size)))
}

function subscribeReducedMotion(notify: () => void): () => void {
  const query = window.matchMedia("(prefers-reduced-motion: reduce)")
  query.addEventListener("change", notify)
  return () => query.removeEventListener("change", notify)
}

function readReducedMotion(): boolean {
  return window.matchMedia("(prefers-reduced-motion: reduce)").matches
}

function readReducedMotionOnServer(): boolean {
  return false
}

interface FailureStore {
  subscribe: (notify: () => void) => () => void
  get: () => boolean
  fail: () => void
}

function createFailureStore(): FailureStore {
  let failed = false
  const listeners = new Set<() => void>()
  return {
    subscribe: (notify) => {
      listeners.add(notify)
      return () => listeners.delete(notify)
    },
    get: () => failed,
    fail: () => {
      if (failed) return
      failed = true
      for (const notify of listeners) notify()
    },
  }
}

function notFailed(): boolean {
  return false
}

function Can({
  canTexture,
  textureRevision,
  letteringTexture,
  colors,
  tabIcon,
  offsetU,
  variant,
  spin,
  interactive,
  label,
  size,
  onError,
  style,
  ...props
}: CanProps) {
  const hostRef = useRef<HTMLDivElement>(null)
  const rendererRef = useRef<CanRenderer | null>(null)
  const [failure] = useState(createFailureStore)
  const failed = useSyncExternalStore(failure.subscribe, failure.get, notFailed)
  const reducedMotion = useSyncExternalStore(subscribeReducedMotion, readReducedMotion, readReducedMotionOnServer)
  const { base, ink, tab, accent } = colors
  const px = canSize(size)
  const reportError = useEffectEvent((kind: CanErrorKind) => onError?.(kind))
  const currentProps = useEffectEvent((): CanRendererProps => ({
    canTexture,
    textureRevision,
    letteringTexture,
    colors: { base, ink, tab, accent },
    tabIcon,
    offsetU,
    variant,
    spin,
    reducedMotion,
    interactive,
  }))

  useEffect(() => {
    const host = hostRef.current
    if (!host) return undefined
    const canvas = document.createElement("canvas")
    canvas.style.display = "block"
    canvas.style.width = "100%"
    canvas.style.height = "100%"
    host.append(canvas)
    let renderer: CanRenderer
    try {
      renderer = createCanRenderer(canvas, currentProps(), { onError: (kind) => reportError(kind) })
    } catch (error) {
      canvas.remove()
      if (error instanceof WebGLUnavailableError) {
        failure.fail()
        reportError("webgl")
        return undefined
      }
      throw error
    }
    rendererRef.current = renderer
    return () => {
      rendererRef.current = null
      renderer.dispose()
      canvas.remove()
    }
  }, [failure])

  useEffect(() => {
    rendererRef.current?.update({
      canTexture,
      textureRevision,
      letteringTexture,
      colors: { base, ink, tab, accent },
      tabIcon,
      offsetU,
      variant,
      spin,
      reducedMotion,
      interactive,
    })
  }, [
    canTexture,
    textureRevision,
    letteringTexture,
    base,
    ink,
    tab,
    accent,
    tabIcon,
    offsetU,
    variant,
    spin,
    reducedMotion,
    interactive,
  ])

  return (
    <div
      ref={hostRef}
      data-slot="can"
      data-state={failed ? "unavailable" : "ready"}
      role="img"
      aria-label={label}
      style={{ width: px, height: px, ...style }}
      {...props}
    />
  )
}

export { Can }
