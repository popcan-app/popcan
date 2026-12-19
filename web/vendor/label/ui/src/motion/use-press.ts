import { animate, useMotionValue, useReducedMotionConfig, type MotionValue } from "motion/react"
import { useRef, type FocusEvent, type KeyboardEvent, type PointerEvent } from "react"
import { press, spring } from "./tokens"

export interface PressOptions {
  tilt?: number
  scale?: number
  lift?: number
  disabled?: boolean
}

export interface PressStyle {
  rotateX: MotionValue<number>
  rotateY: MotionValue<number>
  scale: MotionValue<number>
  transformPerspective: MotionValue<number>
  "--lift": MotionValue<number>
}

export interface PressHandlers<T extends HTMLElement> {
  onPointerDown: (event: PointerEvent<T>) => void
  onPointerMove: (event: PointerEvent<T>) => void
  onPointerUp: (event: PointerEvent<T>) => void
  onPointerCancel: (event: PointerEvent<T>) => void
  onPointerEnter: (event: PointerEvent<T>) => void
  onPointerLeave: (event: PointerEvent<T>) => void
  onKeyDown: (event: KeyboardEvent<T>) => void
  onKeyUp: (event: KeyboardEvent<T>) => void
  onBlur: (event: FocusEvent<T>) => void
}

const clamp = (value: number) => Math.min(1, Math.max(-1, value))
const isActivation = (key: string) => key === " " || key === "Enter"

export function usePress<T extends HTMLElement>({
  tilt = press.tilt,
  scale = press.scale,
  lift = press.lift,
  disabled = false,
}: PressOptions = {}): { style: PressStyle; handlers: PressHandlers<T> } {
  const rotateX = useMotionValue(0)
  const rotateY = useMotionValue(0)
  const size = useMotionValue(1)
  const perspective = useMotionValue(600)
  const elevation = useMotionValue(lift)
  const reduced = useReducedMotionConfig()
  const state = useRef({ down: false, hover: false })

  const to = (value: MotionValue<number>, target: number) => {
    if (reduced) value.jump(target)
    else animate(value, target, spring.press)
  }

  const rest = () => {
    to(rotateX, 0)
    to(rotateY, 0)
    to(size, 1)
    to(elevation, state.current.hover && lift > 0 ? lift + press.hoverLift : lift)
  }

  const pressAt = (element: T, x?: number, y?: number) => {
    to(elevation, 0)
    if (reduced) return
    const rect = element.getBoundingClientRect()
    perspective.jump(Math.max(rect.width, rect.height) * 3 + 200)
    const nx = x === undefined || rect.width === 0 ? 0 : clamp(((x - rect.left) / rect.width) * 2 - 1)
    const ny = y === undefined || rect.height === 0 ? 0 : clamp(((y - rect.top) / rect.height) * 2 - 1)
    to(rotateX, -ny * tilt)
    to(rotateY, nx * tilt)
    to(size, scale)
  }

  const release = () => {
    if (!state.current.down) return
    state.current.down = false
    rest()
  }

  return {
    style: { rotateX, rotateY, scale: size, transformPerspective: perspective, "--lift": elevation },
    handlers: {
      onPointerDown: (event) => {
        if (disabled || event.button !== 0) return
        state.current.down = true
        pressAt(event.currentTarget, event.clientX, event.clientY)
      },
      onPointerMove: (event) => {
        if (state.current.down) pressAt(event.currentTarget, event.clientX, event.clientY)
      },
      onPointerUp: release,
      onPointerCancel: release,
      onPointerEnter: (event) => {
        if (disabled || event.pointerType !== "mouse") return
        state.current.hover = true
        if (!state.current.down) rest()
      },
      onPointerLeave: (event) => {
        state.current.hover = false
        if (event.pointerType === "mouse" || state.current.down) {
          state.current.down = false
          rest()
        }
      },
      onKeyDown: (event) => {
        if (disabled || event.repeat || !isActivation(event.key)) return
        state.current.down = true
        pressAt(event.currentTarget)
      },
      onKeyUp: (event) => {
        if (isActivation(event.key)) release()
      },
      onBlur: release,
    },
  }
}
