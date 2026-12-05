export * from "./catalog"
export * from "./tab-icon"
export * from "./wear"
export { Can, CAN_DEFAULT_SIZE, CAN_MAX_SIZE, canSize, type CanProps } from "./can"
export { drawFlatIcon, type FlatIconOptions } from "./flat-icon"
export { LID_R, LID_Y, PRINT_LENGTH, PROFILE, TAB } from "./geometry"
export { PATTERNS, paintPattern, type Pattern } from "./patterns"
export {
  CAN_VIEWS,
  SPIN_RADIANS_PER_SECOND,
  createCanRenderer,
  resolveColors,
  textureChange,
  textureUrlAllowed,
  variantOf,
  wrapOffset,
  type CanColors,
  type CanErrorKind,
  type CanRendererProps,
  type CanRenderer,
  type CanRendererOptions,
  type CanTextureSource,
  type CanVariant,
  type ResolvedColors,
  type TextureChange,
} from "./renderer"
export { FLIGHT_MS, VIEWS, createCanScene, type CanScene, type CanView, type Frames } from "./scene"
export { WebGLUnavailableError, cameraPosition, type Vec3, type ViewSpec } from "./stage"
export { createSurface } from "./surface"
export {
  BOTTOM_SIZE,
  LETTERING_BOX,
  LID_SIZE,
  PRINT_SIZE,
  THUMB_SCRATCH_SIZE,
  THUMB_SIZE,
  paintFlavourThumb,
} from "./textures"
