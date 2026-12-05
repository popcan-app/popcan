import * as THREE from "three"

import { TAB_ICON_VIEWBOX, tabIconOutline, type Pt } from "./tab-icon"
import { dentAt, type Dent } from "./wear"

export type { Pt } from "./tab-icon"
type Tri = [number, number, number]

export const LID_Y = 4.98
export const PRINT_LENGTH = 4.786
export const LID_R = 0.8

export const PROFILE: { bottom: readonly Pt[]; print: readonly Pt[]; rim: readonly Pt[] } = {
  bottom: [
    [0, 0.42],
    [0.25, 0.4],
    [0.45, 0.33],
    [0.58, 0.22],
    [0.66, 0.11],
    [0.71, 0.03],
    [0.75, 0],
    [0.79, 0.012],
    [0.85, 0.06],
    [0.91, 0.12],
    [0.95, 0.17],
  ],
  print: [
    [0.95, 0.17],
    [0.98, 0.23],
    [0.997, 0.3],
    [1, 0.4],
    [1, 1.6],
    [1, 3],
    [1, 4.45],
    [0.995, 4.55],
    [0.97, 4.68],
    [0.93, 4.8],
    [0.9, 4.88],
    [0.885, 4.93],
  ],
  rim: [
    [0.885, 4.93],
    [0.893, 4.97],
    [0.9, 5.02],
    [0.893, 5.065],
    [0.875, 5.08],
    [0.858, 5.065],
    [0.852, 5.02],
    [0.845, 4.94],
    [0.838, 4.9],
    [0.828, 4.89],
    [0.82, 4.9],
    [0.815, 4.94],
    [0.81, 4.97],
    [0.8, LID_Y],
  ],
}

const ORIGIN: Pt = [0, 0]
const at = (pts: readonly Pt[], i: number): Pt => pts[i] ?? ORIGIN

const curveOf = (pts: readonly Pt[]) =>
  new THREE.CatmullRomCurve3(
    pts.map(([r, y]) => new THREE.Vector3(r, y, 0)),
    false,
    "centripetal",
  )

export const lathe = (pts: readonly Pt[], n: number): { geo: THREE.LatheGeometry; length: number } => {
  const c = curveOf(pts)
  return {
    geo: new THREE.LatheGeometry(
      c.getSpacedPoints(n).map((p) => new THREE.Vector2(Math.max(0, p.x), p.y)),
      160,
    ),
    length: c.getLength(),
  }
}

const thickPath = (pts: readonly Pt[], hw: number): Pt[] => {
  const left: Pt[] = []
  const right: Pt[] = []
  pts.forEach((p, i) => {
    const a = at(pts, Math.max(0, i - 1))
    const b = at(pts, Math.min(pts.length - 1, i + 1))
    const dx = b[0] - a[0]
    const dy = b[1] - a[1]
    const len = Math.hypot(dx, dy) || 1
    const nx = -dy / len
    const ny = dx / len
    left.push([p[0] + nx * hw, p[1] + ny * hw])
    right.push([p[0] - nx * hw, p[1] - ny * hw])
  })
  const cap = (p: Pt, from: number, steps: number): Pt[] =>
    Array.from({ length: steps - 1 }, (_, k) => {
      const t = from + (Math.PI * (k + 1)) / steps
      return [p[0] + Math.cos(t) * hw, p[1] + Math.sin(t) * hw] as const
    })
  const end = at(pts, pts.length - 1)
  const start = at(pts, 0)
  const lastLeft = at(left, left.length - 1)
  const firstRight = at(right, 0)
  const ae = Math.atan2(lastLeft[1] - end[1], lastLeft[0] - end[0])
  const as = Math.atan2(firstRight[1] - start[1], firstRight[0] - start[0])
  return [...left, ...cap(end, ae, 10), ...right.toReversed(), ...cap(start, as, 10)]
}

const arcPts = (cx: number, cy: number, r: number, a0: number, a1: number, n: number): Pt[] =>
  Array.from({ length: n + 1 }, (_, i) => {
    const t = a0 + ((a1 - a0) * i) / n
    return [cx + r * Math.cos(t), cy + r * Math.sin(t)] as const
  })

export const TAB = {
  top: -0.3,
  bottom: 0.61,
  topRadius: 0.25,
  bottomRadius: 0.27,
  height: 0.91,
  iconY: 0.36,
  iconSize: 0.24,
} as const
const DISH = { cz: 0.37, rx: 0.2, rz: 0.17, depth: 0.016, bowl: 0.005 }

const smooth = (e0: number, e1: number, x: number) => {
  const t = Math.min(1, Math.max(0, (x - e0) / (e1 - e0)))
  return t * t * (3 - 2 * t)
}

const tabH = (x: number, z: number) => {
  const d = Math.hypot(x / DISH.rx, (z - DISH.cz) / DISH.rz)
  const dish = DISH.depth * (1 - smooth(0.72, 1, d)) + (d < 1 ? DISH.bowl * (1 - d * d) : 0)
  return 0.12 * Math.max(0, z - 0.05) ** 2 - 0.25 * Math.max(0, -z - 0.12) ** 2 - 0.12 * x * x - dish
}

const tabN = (x: number, z: number, v: THREE.Vector3) => {
  const e = 1e-4
  return v
    .set(-(tabH(x + e, z) - tabH(x - e, z)) / (2 * e), 1, -(tabH(x, z + e) - tabH(x, z - e)) / (2 * e))
    .normalize()
}

const bend = <G extends THREE.BufferGeometry>(geo: G): G => {
  const p = geo.getAttribute("position")
  const n = geo.getAttribute("normal")
  const g = new THREE.Vector3()
  const v = new THREE.Vector3()
  for (let i = 0; i < p.count; i++) {
    const x = p.getX(i)
    const z = p.getZ(i)
    p.setY(i, p.getY(i) + tabH(x, z))
    tabN(x, z, g)
    const ny = n.getY(i)
    v.set(n.getX(i) + (g.x / g.y) * ny, ny, n.getZ(i) + (g.z / g.y) * ny).normalize()
    n.setXYZ(i, v.x, v.y, v.z)
  }
  geo.computeBoundingSphere()
  return geo
}

const rimTube = (pts: readonly Pt[], r: number, y: number, segs: number) => {
  const clean = pts.filter((q, i) => {
    const o = at(pts, (i + pts.length - 1) % pts.length)
    return Math.hypot(q[0] - o[0], q[1] - o[1]) > 1e-5
  })
  return new THREE.TubeGeometry(
    new THREE.CatmullRomCurve3(
      clean.map(([x, z]) => new THREE.Vector3(x, y, z)),
      true,
      "centripetal",
    ),
    segs,
    r,
    10,
    true,
  )
}

const densify = (pts: readonly Pt[], step: number): Pt[] =>
  pts
    .flatMap((q, i) => {
      const o = at(pts, (i + 1) % pts.length)
      const n = Math.max(1, Math.ceil(Math.hypot(o[0] - q[0], o[1] - q[1]) / step))
      return Array.from({ length: n }, (_, k): Pt => [q[0] + ((o[0] - q[0]) * k) / n, q[1] + ((o[1] - q[1]) * k) / n])
    })
    .filter((q, i, a) => {
      if (i === 0) return true
      const p = at(a, i - 1)
      return Math.hypot(q[0] - p[0], q[1] - p[1]) > 1e-6
    })

export const inPoly = (pts: readonly Pt[], x: number, z: number): boolean => {
  let inside = false
  for (let i = 0, j = pts.length - 1; i < pts.length; j = i++) {
    const [xi, zi] = at(pts, i)
    const [xj, zj] = at(pts, j)
    if (zi > z !== zj > z && x < ((xj - xi) * (z - zi)) / (zj - zi) + xi) inside = !inside
  }
  return inside
}

const segDist = (pts: readonly Pt[], x: number, z: number) => {
  let best = Infinity
  for (let i = 0; i < pts.length; i++) {
    const [ax, az] = at(pts, i)
    const [bx, bz] = at(pts, (i + 1) % pts.length)
    const dx = bx - ax
    const dz = bz - az
    const t = Math.max(0, Math.min(1, ((x - ax) * dx + (z - az) * dz) / (dx * dx + dz * dz || 1)))
    best = Math.min(best, Math.hypot(x - ax - t * dx, z - az - t * dz))
  }
  return best
}

const V = (q: Pt) => new THREE.Vector2(q[0], q[1])

const sheet = (outer: readonly Pt[], holes: readonly (readonly Pt[])[], thick: number) => {
  const loops = [outer, ...holes]
  const solid = (x: number, z: number) => inPoly(outer, x, z) && !holes.some((h) => inPoly(h, x, z))
  const steiner: Pt[] = []
  const xs = outer.map((q) => q[0])
  const zs = outer.map((q) => q[1])
  const step = 0.011
  for (let x = Math.min(...xs) + step / 2; x < Math.max(...xs); x += step) {
    for (let z = Math.min(...zs) + step / 2; z < Math.max(...zs); z += step) {
      const zz = z + ((Math.round(x / step) % 2) * step) / 2
      if (solid(x, zz) && loops.every((l) => segDist(l, x, zz) > step * 0.45)) steiner.push([x, zz])
    }
  }
  const all: Pt[] = [...outer, ...holes.flat(), ...steiner]
  const pt = (i: number) => at(all, i)
  const faces = THREE.ShapeUtils.triangulateShape(
    outer.map(V),
    holes.map((h) => h.map(V)),
  )
  const orient = (a: number, b: number, c: number) => {
    const A = pt(a)
    const B = pt(b)
    const C = pt(c)
    return (B[0] - A[0]) * (C[1] - A[1]) - (B[1] - A[1]) * (C[0] - A[0])
  }
  const tris: Tri[] = faces.map(([a = 0, b = 0, c = 0]): Tri => (orient(a, b, c) > 0 ? [a, b, c] : [a, c, b]))
  const inCircle = (a: number, b: number, c: number, d: number) => {
    const [ax, az] = pt(a)
    const [bx, bz] = pt(b)
    const [cx, cz] = pt(c)
    const [dx, dz] = pt(d)
    const A = [ax - dx, az - dz] as const
    const B = [bx - dx, bz - dz] as const
    const C = [cx - dx, cz - dz] as const
    const la = A[0] * A[0] + A[1] * A[1]
    const lb = B[0] * B[0] + B[1] * B[1]
    const lc = C[0] * C[0] + C[1] * C[1]
    return A[0] * (B[1] * lc - lb * C[1]) - A[1] * (B[0] * lc - lb * C[0]) + la * (B[0] * C[1] - B[1] * C[0])
  }
  const edges = new Map<number, number>()
  const next3 = (t: Tri, k: number) => t[(k + 1) % 3] ?? 0
  const setTri = (ti: number, t: Tri) => {
    const old = tris[ti]
    if (old)
      old.forEach((x, k) => {
        const key = x * 65536 + next3(old, k)
        if (edges.get(key) === ti) edges.delete(key)
      })
    tris[ti] = t
    t.forEach((x, k) => edges.set(x * 65536 + next3(t, k), ti))
  }
  tris.forEach((t, ti) => t.forEach((x, k) => edges.set(x * 65536 + next3(t, k), ti)))
  const legal = (ti: number, a: number, b: number, p: number, depth: number): boolean => {
    const i2 = edges.get(b * 65536 + a)
    if (i2 === undefined || depth > 400) return false
    const d = tris[i2]?.find((x) => x !== a && x !== b)
    if (d === undefined) return false
    if (!(inCircle(a, b, p, d) > 1e-14 && orient(a, d, p) > 0 && orient(d, b, p) > 0)) return false
    setTri(ti, [a, d, p])
    setTri(i2, [d, b, p])
    legal(ti, a, d, p, depth + 1)
    legal(i2, d, b, p, depth + 1)
    return true
  }
  const base = outer.length + holes.reduce((n, h) => n + h.length, 0)
  let walkFrom = 0
  for (let si = 0; si < steiner.length; si++) {
    const pi = base + si
    const inside = ([a, b, c]: Tri) => orient(a, b, pi) > 1e-12 && orient(b, c, pi) > 1e-12 && orient(c, a, pi) > 1e-12
    const insideAt = (i: number) => {
      const t = tris[i]
      return t !== undefined && inside(t)
    }
    let ti = walkFrom
    let steps = 0
    while (ti >= 0 && steps++ < 4000 && !insideAt(ti)) {
      const t = tris[ti]
      let next = -1
      if (t) {
        for (let k = 0; k < 3; k++) {
          const a = t[k] ?? 0
          const b = next3(t, k)
          if (orient(a, b, pi) <= 1e-12) {
            const n = edges.get(b * 65536 + a)
            if (n !== undefined) {
              next = n
              break
            }
          }
        }
      }
      ti = next
    }
    if (ti < 0 || !insideAt(ti)) ti = tris.findLastIndex(inside)
    const found = tris[ti]
    if (ti < 0 || !found) continue
    const [a, b, c] = found
    const t2 = tris.length
    const t3 = t2 + 1
    setTri(ti, [a, b, pi])
    setTri(t2, [b, c, pi])
    setTri(t3, [c, a, pi])
    legal(ti, a, b, pi, 0)
    legal(t2, b, c, pi, 0)
    legal(t3, c, a, pi, 0)
    walkFrom = t3
  }
  for (let pass = 0; pass < 30; pass++) {
    let flips = 0
    for (let ti = 0; ti < tris.length; ti++) {
      const t = tris[ti]
      if (!t) continue
      for (let k = 0; k < 3; k++)
        if (legal(ti, t[k] ?? 0, t[(k + 1) % 3] ?? 0, t[(k + 2) % 3] ?? 0, 380)) {
          flips++
          break
        }
    }
    if (!flips) break
  }
  const pos: number[] = []
  const nor: number[] = []
  const v = new THREE.Vector3()
  const push = (x: number, y: number, z: number, n: THREE.Vector3) => {
    pos.push(x, y, z)
    nor.push(n.x, n.y, n.z)
  }
  for (const [ia, ib, ic] of tris) {
    const a = pt(ia)
    let b = pt(ib)
    let c = pt(ic)
    if ((b[1] - a[1]) * (c[0] - a[0]) - (b[0] - a[0]) * (c[1] - a[1]) < 0) [b, c] = [c, b]
    for (const q of [a, b, c]) {
      tabN(q[0], q[1], v)
      push(q[0], tabH(q[0], q[1]) + thick / 2, q[1], v)
    }
    for (const q of [a, c, b]) {
      tabN(q[0], q[1], v)
      push(q[0], tabH(q[0], q[1]) - thick / 2, q[1], v.negate())
    }
  }
  for (const loop of loops) {
    for (let i = 0; i < loop.length; i++) {
      const a = at(loop, i)
      const b = at(loop, (i + 1) % loop.length)
      const dx = b[0] - a[0]
      const dz = b[1] - a[1]
      const len = Math.hypot(dx, dz) || 1
      let nx = dz / len
      let nz = -dx / len
      const mx = (a[0] + b[0]) / 2
      const mz = (a[1] + b[1]) / 2
      if (solid(mx + nx * 1e-4, mz + nz * 1e-4)) {
        nx = -nx
        nz = -nz
      }
      const n = v.set(nx, 0, nz)
      const ha = tabH(a[0], a[1])
      const hb = tabH(b[0], b[1])
      const t = thick / 2
      const A = [a[0], ha + t, a[1]] as const
      const B = [b[0], hb + t, b[1]] as const
      const C = [b[0], hb - t, b[1]] as const
      const D = [a[0], ha - t, a[1]] as const
      type P3 = readonly [number, number, number]
      const tri = (p1: P3, p2: P3, p3: P3) => {
        for (const q of [p1, p2, p3]) push(q[0], q[1], q[2], n)
      }
      const facesOut =
        nx * ((B[1] - A[1]) * (D[2] - A[2]) - (B[2] - A[2]) * (D[1] - A[1])) +
          nz * ((B[0] - A[0]) * (D[1] - A[1]) - (B[1] - A[1]) * (D[0] - A[0])) >
        0
      if (facesOut) {
        tri(A, B, D)
        tri(B, C, D)
      } else {
        tri(A, D, B)
        tri(B, D, C)
      }
    }
  }
  const geo = new THREE.BufferGeometry()
  geo.setAttribute("position", new THREE.Float32BufferAttribute(pos, 3))
  geo.setAttribute("normal", new THREE.Float32BufferAttribute(nor, 3))
  geo.computeBoundingSphere()
  return geo
}

export const tabGeometries = (iconPath: string | null): THREE.BufferGeometry[] => {
  const cTop = TAB.top + TAB.topRadius
  const cBottom = TAB.bottom - TAB.bottomRadius
  const outline = densify(
    [
      ...arcPts(0, cTop, TAB.topRadius, Math.PI, Math.PI * 2, 48),
      ...arcPts(0, cBottom, TAB.bottomRadius, 0, Math.PI, 48),
    ],
    0.012,
  )
  const slotLine: Pt[] = [
    [-0.145, -0.085],
    [-0.145, 0.02],
    ...arcPts(0, 0.02, 0.145, Math.PI, 0, 40).slice(1, -1),
    [0.145, 0.02],
    [0.145, -0.085],
  ]
  const slot = densify(thickPath(slotLine, 0.0225), 0.012)
  const icon = iconPath === null ? [] : tabIconOutline(iconPath).points
  if (icon.length === 0)
    return [sheet(outline, [slot], 0.009), bend(rimTube(outline, 0.014, 0, 300)), bend(rimTube(slot, 0.006, 0, 200))]
  const k = TAB.iconSize / TAB_ICON_VIEWBOX
  const half = TAB_ICON_VIEWBOX / 2
  const iconPts = densify(
    icon.map(([x, y]): Pt => [(x - half) * k, (y - half) * k + TAB.iconY]),
    0.008,
  )
  return [
    sheet(outline, [slot, iconPts], 0.009),
    bend(rimTube(outline, 0.014, 0, 300)),
    bend(rimTube(iconPts, 0.0065, 0, 200)),
    bend(rimTube(slot, 0.006, 0, 200)),
  ]
}

export const rivetGeometry = (): THREE.LatheGeometry =>
  new THREE.LatheGeometry(
    (
      [
        [0, 0.03],
        [0.022, 0.028],
        [0.04, 0.02],
        [0.05, 0.006],
        [0.052, 0],
      ] as const
    ).map(([r, y]) => new THREE.Vector2(r, y)),
    48,
  )

export const bottomUv = (geo: THREE.BufferGeometry): void => {
  const pa = geo.getAttribute("position")
  const uv = geo.getAttribute("uv")
  for (let i = 0; i < pa.count; i++) uv.setXY(i, (pa.getX(i) + 1) / 2, (1 - pa.getZ(i)) / 2)
}

export interface SurfaceBase {
  position: Float32Array
  normal: Float32Array
}

export function surfaceBase(geo: THREE.BufferGeometry): SurfaceBase {
  return {
    position: Float32Array.from(geo.getAttribute("position").array),
    normal: Float32Array.from(geo.getAttribute("normal").array),
  }
}

export function applyDents(geo: THREE.BufferGeometry, base: SurfaceBase, dents: readonly Dent[], length: number): void {
  const pos = geo.getAttribute("position")
  const nor = geo.getAttribute("normal")
  const uv = geo.getAttribute("uv")
  const n = new THREE.Vector3()
  const tu = new THREE.Vector3()
  const tv = new THREE.Vector3()
  for (let i = 0; i < pos.count; i++) {
    const px = base.position[i * 3] ?? 0
    const py = base.position[i * 3 + 1] ?? 0
    const pz = base.position[i * 3 + 2] ?? 0
    n.set(base.normal[i * 3] ?? 0, base.normal[i * 3 + 1] ?? 0, base.normal[i * 3 + 2] ?? 1)
    const field = dents.length ? dentAt(dents, uv.getX(i), (1 - uv.getY(i)) * length, length) : null
    if (!field || field.depth === 0) {
      pos.setXYZ(i, px, py, pz)
      nor.setXYZ(i, n.x, n.y, n.z)
      continue
    }
    const phi = Math.atan2(px, pz)
    tu.set(Math.cos(phi), 0, -Math.sin(phi))
    tv.crossVectors(n, tu).normalize().negate()
    pos.setXYZ(i, px - n.x * field.depth, py - n.y * field.depth, pz - n.z * field.depth)
    n.addScaledVector(tu, field.du).addScaledVector(tv, field.dv).normalize()
    nor.setXYZ(i, n.x, n.y, n.z)
  }
  pos.needsUpdate = true
  nor.needsUpdate = true
  geo.computeBoundingSphere()
}
