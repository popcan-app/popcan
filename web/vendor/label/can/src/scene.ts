import * as THREE from "three"
import { OrbitControls } from "three/examples/jsm/controls/OrbitControls.js"
import { ICONS, LIDS, changedParts, clampState, type CanState, type DirtyParts } from "./catalog"
import { applyDents, surfaceBase } from "./geometry"
import { createStage, type ViewSpec } from "./stage"
import { context2d, createSurface } from "./surface"
import {
  BOTTOM_SIZE,
  LID_SIZE,
  PRINT_SIZE,
  createPatternCache,
  paintBottom,
  paintGrain,
  paintLid,
  paintPrint,
} from "./textures"
import { paintLidWear, paintPrintWear, paintWearBump, wearPlan, type WearPlan } from "./wear"

export { WebGLUnavailableError, cameraPosition, type Vec3, type ViewSpec } from "./stage"

export type CanView = "lid" | "three" | "side" | "under"

export interface CanScene {
  set(state: CanState): void
  fly(view: CanView): void
  setReducedMotion(reduced: boolean): void
  refreshFonts(): void
  dispose(): void
}

export const VIEWS: Record<CanView, ViewSpec> = {
  lid: { t: [0, 4.9, 0], d: 2.7, p: 0.16, a: 0 },
  three: { t: [0, 4.1, 0], d: 5.4, p: 0.95, a: 0.55 },
  side: { t: [0, 2.54, 0], d: 10.6, p: 1.45, a: 0.2 },
  under: { t: [0, 0.4, 0], d: 3.4, p: 2.6, a: 0.25 },
}

export const FLIGHT_MS = 800

export const easeOut = (x: number): number => 1 - Math.pow(1 - x, 3)

export interface Flight {
  from: ViewSpec
  to: ViewSpec
  t0: number
}

export function flightStart(from: ViewSpec, to: ViewSpec, t0: number): Flight {
  let da = to.a - from.a
  da = Math.atan2(Math.sin(da), Math.cos(da))
  return { from, to: { ...to, a: from.a + da }, t0 }
}

export function flightAt(flight: Flight, now: number): { view: ViewSpec; done: boolean } {
  const k = Math.min(1, (now - flight.t0) / FLIGHT_MS)
  const e = easeOut(k)
  const f = flight.from
  const t = flight.to
  const lerp = (a: number, b: number) => a + (b - a) * e
  return {
    view: {
      t: [lerp(f.t[0], t.t[0]), lerp(f.t[1], t.t[1]), lerp(f.t[2], t.t[2])],
      d: lerp(f.d, t.d),
      p: lerp(f.p, t.p),
      a: lerp(f.a, t.a),
    },
    done: k === 1,
  }
}

export function sameState(a: CanState, b: CanState): boolean {
  return (Object.keys(a) as (keyof CanState)[]).every((key) => a[key] === b[key])
}

export interface Frames {
  request: (cb: (now: number) => void) => number
  cancel: (handle: number) => void
}

export interface RepaintQueue {
  set(state: CanState): void
  flush(parts?: Partial<DirtyParts>): void
  cancel(): void
}

const CLEAN: DirtyParts = { print: false, lid: false, bottom: false, tab: false, wear: false }

export function createRepaintQueue(
  initial: CanState,
  frames: Frames,
  apply: (state: CanState, dirty: DirtyParts) => void,
): RepaintQueue {
  let current = initial
  let dirty = CLEAN
  let handle: number | null = null
  const flush = (parts: Partial<DirtyParts> = {}) => {
    const d: DirtyParts = {
      print: dirty.print || (parts.print ?? false),
      lid: dirty.lid || (parts.lid ?? false),
      bottom: dirty.bottom || (parts.bottom ?? false),
      tab: dirty.tab || (parts.tab ?? false),
      wear: dirty.wear || (parts.wear ?? false),
    }
    dirty = CLEAN
    apply(current, d)
  }
  return {
    set(next) {
      if (sameState(current, next)) return
      const parts = changedParts(current, next)
      dirty = {
        print: dirty.print || parts.print,
        lid: dirty.lid || parts.lid,
        bottom: dirty.bottom || parts.bottom,
        tab: dirty.tab || parts.tab,
        wear: dirty.wear || parts.wear,
      }
      current = next
      if (handle !== null) return
      handle = frames.request(() => {
        handle = null
        flush()
      })
    },
    flush,
    cancel() {
      if (handle !== null) frames.cancel(handle)
      handle = null
    },
  }
}

export function createCanScene(opts: {
  canvas: HTMLCanvasElement
  container: HTMLElement
  state: CanState
  reducedMotion: boolean
}): CanScene {
  const { canvas, container } = opts
  let reducedMotion = opts.reducedMotion
  let current = clampState(opts.state)
  const stage = createStage(canvas, globalThis.devicePixelRatio)
  const { renderer, camera } = stage
  const { alu, print: printMat, lid: lidMat } = stage.materials
  const print = stage.print
  let disposed = false

  const printCanvas = createSurface(PRINT_SIZE.width, PRINT_SIZE.height)
  const bottomCanvas = createSurface(BOTTOM_SIZE, BOTTOM_SIZE)
  const lidCanvas = createSurface(LID_SIZE, LID_SIZE)
  const bumpCanvas = createSurface(LID_SIZE, LID_SIZE)
  const grainCanvas = createSurface(1, 1)
  const printBumpCanvas = createSurface(1, 1)
  const patternCache = createPatternCache()

  const printTex = new THREE.CanvasTexture(printCanvas)
  printTex.encoding = THREE.sRGBEncoding
  printTex.anisotropy = renderer.capabilities.getMaxAnisotropy()
  printTex.wrapS = THREE.RepeatWrapping
  paintGrain(grainCanvas)
  printBumpCanvas.width = grainCanvas.width
  printBumpCanvas.height = grainCanvas.height
  const grainTex = new THREE.CanvasTexture(printBumpCanvas)
  grainTex.wrapS = THREE.RepeatWrapping
  printMat.map = printTex
  printMat.bumpMap = grainTex
  const lidTex = new THREE.CanvasTexture(lidCanvas)
  lidTex.encoding = THREE.sRGBEncoding
  lidTex.anisotropy = printTex.anisotropy
  const bumpTex = new THREE.CanvasTexture(bumpCanvas)
  lidMat.map = lidTex
  lidMat.bumpMap = bumpTex
  const bottomTex = new THREE.CanvasTexture(bottomCanvas)
  bottomTex.encoding = THREE.sRGBEncoding
  bottomTex.anisotropy = renderer.capabilities.getMaxAnisotropy()
  alu.map = bottomTex
  const printBase = surfaceBase(print.geo)
  const buildTab = (state: CanState) => stage.setTab(ICONS[state.icon] ?? ICONS.spark)
  buildTab(current)

  const controls = new OrbitControls(camera, renderer.domElement)
  controls.enableDamping = true
  controls.enablePan = false
  controls.minDistance = 1.4
  controls.maxDistance = 20
  controls.autoRotateSpeed = 1.1
  const place = (v: ViewSpec) => stage.place(v, controls.target)
  let flight: Flight | null = null
  const fly = (name: CanView) => {
    if (disposed || !Object.hasOwn(VIEWS, name)) return
    const to = VIEWS[name]
    if (reducedMotion) {
      place(to)
      controls.update()
      return
    }
    const off = camera.position.clone().sub(controls.target)
    const sph = new THREE.Spherical().setFromVector3(off)
    const [tx, ty, tz] = controls.target.toArray()
    flight = flightStart({ t: [tx, ty, tz], d: sph.radius, p: sph.phi, a: sph.theta }, to, performance.now())
  }
  const onStart = () => {
    flight = null
  }
  const onDblClick = () => fly("three")
  controls.addEventListener("start", onStart)
  renderer.domElement.addEventListener("dblclick", onDblClick)
  place(VIEWS.three)

  const resize = () =>
    stage.resize(canvas.clientWidth || container.clientWidth, canvas.clientHeight || container.clientHeight)
  const ro = new ResizeObserver(resize)
  ro.observe(canvas)
  resize()

  let plan: WearPlan = wearPlan(current.serial)
  const apply = (state: CanState, dirty: DirtyParts) => {
    if (disposed) return
    current = state
    if (dirty.wear || plan.serial !== state.serial) plan = wearPlan(state.serial)
    const L = Object.hasOwn(LIDS, state.lid) ? LIDS[state.lid] : LIDS.silver
    stage.setMetal(L.metal)
    const soft = state.labelFinish !== "gloss"
    printMat.roughness = soft ? 0.62 : 0.32
    printMat.clearcoat = soft ? 0.12 : 0.6
    printMat.clearcoatRoughness = soft ? 0.5 : 0.18
    printMat.metalness = soft ? 0.3 : 0.45
    printMat.bumpScale = soft ? 0.006 : 0.0015
    if (state.tab === "metal") stage.setTabFinish(L.metal, true)
    else stage.setTabFinish(state.color, false)
    if (dirty.print) {
      paintPrint(printCanvas, state, print.length, patternCache)
      paintPrintWear(context2d(printCanvas), printCanvas.width, printCanvas.height, plan, L.metal)
      printTex.needsUpdate = true
    }
    if (dirty.bottom) {
      paintBottom(bottomCanvas, state)
      bottomTex.needsUpdate = true
    }
    if (dirty.lid) {
      paintLid(lidCanvas, bumpCanvas, state)
      paintLidWear(context2d(bumpCanvas), LID_SIZE, plan)
      lidTex.needsUpdate = true
      bumpTex.needsUpdate = true
    }
    if (dirty.tab) buildTab(state)
    if (dirty.wear) {
      paintWearBump(context2d(printBumpCanvas), grainCanvas, printBumpCanvas.width, printBumpCanvas.height, plan)
      grainTex.needsUpdate = true
      applyDents(print.geo, printBase, plan.dents, print.length)
    }
    controls.autoRotate = state.spin && !reducedMotion
  }

  const frames: Frames = {
    request: (cb) => requestAnimationFrame(cb),
    cancel: (handle) => cancelAnimationFrame(handle),
  }
  const queue = createRepaintQueue(current, frames, apply)

  let loopHandle = 0
  const loop = (now: number) => {
    if (flight) {
      const step = flightAt(flight, now)
      place(step.view)
      if (step.done) flight = null
    }
    controls.update()
    stage.render()
    loopHandle = requestAnimationFrame(loop)
  }

  queue.flush({ print: true, lid: true, bottom: true, wear: true })
  loopHandle = requestAnimationFrame(loop)

  return {
    set: (state) => {
      if (!disposed) queue.set(clampState(state))
    },
    fly,
    refreshFonts: () => {
      if (!disposed) queue.flush({ print: true, lid: true, bottom: true })
    },
    setReducedMotion: (reduced) => {
      reducedMotion = reduced
      if (reduced) flight = null
      controls.autoRotate = current.spin && !reducedMotion
    },
    dispose: () => {
      if (disposed) return
      disposed = true
      queue.cancel()
      cancelAnimationFrame(loopHandle)
      ro.disconnect()
      controls.removeEventListener("start", onStart)
      renderer.domElement.removeEventListener("dblclick", onDblClick)
      controls.dispose()
      for (const tex of [printTex, grainTex, lidTex, bumpTex, bottomTex]) tex.dispose()
      stage.dispose()
    },
  }
}
