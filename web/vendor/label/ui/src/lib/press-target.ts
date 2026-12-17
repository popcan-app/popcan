import { createElement, type ComponentProps, type ReactNode } from "react"

export type PressTargetProps<Own extends object> = Own &
  (
    | ({ href: string; disabled?: undefined } & Omit<ComponentProps<"a">, keyof Own | "href" | "children">)
    | ({ href?: undefined } & Omit<ComponentProps<"button">, keyof Own | "children">)
  )

interface RenderedProps {
  href?: string
  children: ReactNode
  className: string
  "data-slot": string
  [name: string]: unknown
}

export function pressTarget(props: RenderedProps): ReactNode {
  return props.href === undefined ? createElement("button", { type: "button", ...props }) : createElement("a", props)
}
