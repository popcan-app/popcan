export interface FakeCanvas {
  width: number
  height: number
  calls: string[]
  getContext: (kind: string) => CanvasRenderingContext2D
}

const fmt = (v: unknown): string => {
  if (typeof v === "number") return Number.isFinite(v) ? String(Math.round(v * 1000) / 1000) : `!${String(v)}`
  if (typeof v === "string") return JSON.stringify(v)
  if (v && typeof v === "object" && "fakeId" in v) return (v as { fakeId: string }).fakeId
  return typeof v
}

let serial = 0

function fakeObject(name: string, calls: string[]): object {
  const id = `${name}#${serial++}`
  return new Proxy(
    { fakeId: id },
    {
      get(target, prop) {
        if (prop === "fakeId") return target.fakeId
        if (typeof prop === "symbol") return undefined
        return (...args: unknown[]) => {
          calls.push(`${id}.${prop}(${args.map(fmt).join(",")})`)
        }
      },
    },
  )
}

export function createFakeCanvas(width = 300, height = 150, calls: string[] = []): FakeCanvas {
  const canvas: FakeCanvas = {
    width,
    height,
    calls,
    getContext: () => ctx,
  }
  const state: Record<string, unknown> = { canvas, font: "10px sans-serif", globalAlpha: 1, lineWidth: 1 }
  const methods: Record<string, (...args: unknown[]) => unknown> = {
    createLinearGradient: () => fakeObject("linear", calls),
    createRadialGradient: () => fakeObject("radial", calls),
    createConicGradient: () => fakeObject("conic", calls),
    createPattern: () => fakeObject("pattern", calls),
    measureText: (text) => {
      const size = Number.parseFloat(/(\d+(?:\.\d+)?)px/.exec(String(state.font))?.[1] ?? "10")
      const textWidth = String(text).length * size * 0.6
      return {
        width: textWidth,
        actualBoundingBoxAscent: size * 0.7,
        actualBoundingBoxDescent: size * 0.2,
        actualBoundingBoxLeft: 0,
        actualBoundingBoxRight: textWidth,
        fontBoundingBoxAscent: size * 0.9,
        fontBoundingBoxDescent: size * 0.25,
      }
    },
    getImageData: (_x, _y, w, h) => ({ width: w, height: h, data: new Uint8ClampedArray(Number(w) * Number(h) * 4) }),
    createImageData: (w, h) => ({ width: w, height: h, data: new Uint8ClampedArray(Number(w) * Number(h) * 4) }),
    getTransform: () => ({ a: 1, b: 0, c: 0, d: 1, e: 0, f: 0 }),
    isPointInPath: () => false,
    getLineDash: () => [],
  }
  const ctx = new Proxy(state, {
    get(target, prop) {
      if (typeof prop === "symbol") return undefined
      const method = methods[prop]
      if (method)
        return (...args: unknown[]) => {
          calls.push(`${prop}(${args.map(fmt).join(",")})`)
          return method(...args)
        }
      if (prop in target) return target[prop]
      return (...args: unknown[]) => {
        calls.push(`${prop}(${args.map(fmt).join(",")})`)
      }
    },
    set(target, prop, value) {
      if (typeof prop === "string") {
        target[prop] = value
        calls.push(`${prop}=${fmt(value)}`)
      }
      return true
    },
  }) as unknown as CanvasRenderingContext2D
  return canvas
}

export function installFakeDom(calls: string[] = []): { calls: string[]; restore: () => void } {
  const g = globalThis as Record<string, unknown>
  const previous = { document: g.document, Path2D: g.Path2D }
  g.document = {
    createElement: (tag: string) => {
      if (tag !== "canvas") throw new Error(`unexpected element ${tag}`)
      return createFakeCanvas(300, 150, calls)
    },
  }
  g.Path2D = class {
    readonly fakeId = `path#${serial++}`
    moveTo() {}
    lineTo() {}
    bezierCurveTo() {}
    quadraticCurveTo() {}
    arc() {}
    arcTo() {}
    ellipse() {}
    rect() {}
    roundRect() {}
    closePath() {}
    addPath() {}
  }
  return {
    calls,
    restore: () => {
      g.document = previous.document
      g.Path2D = previous.Path2D
    },
  }
}

export function resetFakeSerial(): void {
  serial = 0
}
