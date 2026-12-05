import * as THREE from "three"
import { RoomEnvironment } from "three/examples/jsm/environments/RoomEnvironment.js"
import { LID_R, LID_Y, PROFILE, bottomUv, lathe, rivetGeometry, tabGeometries } from "./geometry"

export class WebGLUnavailableError extends Error {
  constructor() {
    super("WebGL is unavailable")
    this.name = "WebGLUnavailableError"
  }
}

export type Vec3 = readonly [number, number, number]

export interface ViewSpec {
  t: Vec3
  d: number
  p: number
  a: number
}

export function cameraPosition(v: ViewSpec): Vec3 {
  return [
    v.t[0] + v.d * Math.sin(v.p) * Math.sin(v.a),
    v.t[1] + v.d * Math.cos(v.p),
    v.t[2] + v.d * Math.sin(v.p) * Math.cos(v.a),
  ]
}

export interface CanStage {
  renderer: THREE.WebGLRenderer
  scene: THREE.Scene
  camera: THREE.PerspectiveCamera
  can: THREE.Group
  print: { geo: THREE.LatheGeometry; length: number }
  bottomGeo: THREE.LatheGeometry
  materials: {
    alu: THREE.MeshStandardMaterial
    rim: THREE.MeshStandardMaterial
    print: THREE.MeshPhysicalMaterial
    lid: THREE.MeshStandardMaterial
    tab: THREE.MeshPhysicalMaterial
  }
  setTab(iconPath: string | null): void
  setMetal(metal: string): void
  setTabFinish(color: string, metal: boolean): void
  place(v: ViewSpec, target?: THREE.Vector3): void
  resize(width: number, height: number): void
  render(): void
  dispose(): void
}

const SILVER = "#dfe2e6"

function createRenderer(canvas: HTMLCanvasElement): THREE.WebGLRenderer {
  try {
    return new THREE.WebGLRenderer({ canvas, antialias: true, alpha: true })
  } catch {
    throw new WebGLUnavailableError()
  }
}

export function createStage(canvas: HTMLCanvasElement, pixelRatio: number): CanStage {
  const renderer = createRenderer(canvas)
  renderer.setPixelRatio(Math.min(pixelRatio || 1, 2))
  renderer.outputEncoding = THREE.sRGBEncoding
  renderer.toneMapping = THREE.ACESFilmicToneMapping
  renderer.toneMappingExposure = 0.78
  renderer.shadowMap.enabled = true
  renderer.shadowMap.type = THREE.PCFSoftShadowMap
  const scene = new THREE.Scene()
  const pmrem = new THREE.PMREMGenerator(renderer)
  const room = new RoomEnvironment()
  const envTarget = pmrem.fromScene(room, 0.04)
  room.dispose()
  scene.environment = envTarget.texture
  scene.add(new THREE.HemisphereLight(0xffffff, 0x8a8478, 0.12))
  const key = new THREE.DirectionalLight(0xffffff, 0.9)
  key.position.set(3, 9.5, 4)
  key.target.position.set(0, 2.5, 0)
  key.castShadow = true
  key.shadow.mapSize.set(2048, 2048)
  Object.assign(key.shadow.camera, { left: -3.4, right: 3.4, top: 3.4, bottom: -3.4, near: 2, far: 20 })
  key.shadow.bias = -0.0004
  key.shadow.normalBias = 0.01
  scene.add(key, key.target)
  const groundGeo = new THREE.PlaneGeometry(30, 30)
  const groundMat = new THREE.ShadowMaterial({ opacity: 0.2 })
  const ground = new THREE.Mesh(groundGeo, groundMat)
  ground.rotation.x = -Math.PI / 2
  ground.receiveShadow = true
  scene.add(ground)

  const can = new THREE.Group()
  scene.add(can)
  const alu = new THREE.MeshStandardMaterial({
    color: SILVER,
    metalness: 1,
    roughness: 0.3,
    envMapIntensity: 0.65,
    side: THREE.DoubleSide,
  })
  const rimMat = new THREE.MeshStandardMaterial({
    color: SILVER,
    metalness: 1,
    roughness: 0.26,
    envMapIntensity: 0.65,
    side: THREE.DoubleSide,
  })
  const printMat = new THREE.MeshPhysicalMaterial({
    bumpScale: 0.006,
    metalness: 0.45,
    roughness: 0.36,
    clearcoat: 0.6,
    clearcoatRoughness: 0.18,
    envMapIntensity: 0.6,
    side: THREE.DoubleSide,
  })
  const lidMat = new THREE.MeshStandardMaterial({
    color: SILVER,
    bumpScale: 0.018,
    metalness: 1,
    roughness: 0.32,
    envMapIntensity: 0.65,
  })
  const tabMat = new THREE.MeshPhysicalMaterial({
    metalness: 0.7,
    roughness: 0.28,
    clearcoat: 0.6,
    clearcoatRoughness: 0.2,
    envMapIntensity: 0.6,
  })

  const bottom = lathe(PROFILE.bottom, 90)
  const print = lathe(PROFILE.print, 220)
  const rim = lathe(PROFILE.rim, 140)
  const meshOf = (geo: THREE.BufferGeometry, mat: THREE.Material) => {
    const m = new THREE.Mesh(geo, mat)
    m.castShadow = true
    m.receiveShadow = true
    can.add(m)
    return m
  }
  bottomUv(bottom.geo)
  meshOf(bottom.geo, alu)
  meshOf(print.geo, printMat).rotation.y = Math.PI
  meshOf(rim.geo, rimMat)
  const lidGeo = new THREE.CircleGeometry(LID_R, 160)
  lidGeo.rotateX(-Math.PI / 2)
  const lid = meshOf(lidGeo, lidMat)
  lid.position.y = LID_Y
  lid.castShadow = false
  const tab = new THREE.Group()
  tab.position.y = LID_Y + 0.02
  can.add(tab)
  const clearTab = () => {
    for (const m of tab.children.slice()) {
      if (m instanceof THREE.Mesh) m.geometry.dispose()
      tab.remove(m)
    }
  }
  const setTab = (iconPath: string | null) => {
    clearTab()
    for (const g of tabGeometries(iconPath)) {
      const m = new THREE.Mesh(g, tabMat)
      m.castShadow = true
      m.receiveShadow = true
      tab.add(m)
    }
  }
  const rivetGeo = rivetGeometry()
  const rivet = meshOf(rivetGeo, rimMat)
  rivet.position.y = LID_Y + 0.0245

  const camera = new THREE.PerspectiveCamera(30, 1, 0.05, 100)
  const lookAt = new THREE.Vector3()

  return {
    renderer,
    scene,
    camera,
    can,
    print,
    bottomGeo: bottom.geo,
    materials: { alu, rim: rimMat, print: printMat, lid: lidMat, tab: tabMat },
    setTab,
    setMetal: (metal) => {
      lidMat.color.set(metal)
      alu.color.set(metal)
      rimMat.color.set(metal)
    },
    setTabFinish: (color, metal) => {
      tabMat.color.set(color)
      tabMat.metalness = metal ? 1 : 0.7
      tabMat.roughness = metal ? 0.24 : 0.28
      tabMat.clearcoat = metal ? 0 : 0.6
    },
    place: (v, target = lookAt) => {
      target.set(v.t[0], v.t[1], v.t[2])
      const [x, y, z] = cameraPosition(v)
      camera.position.set(x, y, z)
      camera.lookAt(target)
    },
    resize: (width, height) => {
      if (!width || !height) return
      renderer.setSize(width, height, false)
      camera.aspect = width / height
      camera.fov = width / height < 0.8 ? 40 : 30
      camera.updateProjectionMatrix()
    },
    render: () => renderer.render(scene, camera),
    dispose: () => {
      clearTab()
      for (const geo of [groundGeo, bottom.geo, print.geo, rim.geo, lidGeo, rivetGeo]) geo.dispose()
      for (const mat of [groundMat, alu, rimMat, printMat, lidMat, tabMat]) mat.dispose()
      key.shadow.dispose()
      envTarget.dispose()
      pmrem.dispose()
      renderer.forceContextLoss()
      renderer.dispose()
    },
  }
}
