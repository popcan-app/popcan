import { POPCAN_MARK_PATHS } from "@popcan/brand"
import { cn } from "@popcan/ui"
import type { ReactNode } from "react"

export type Art = "can" | "touch" | "dots" | "key" | "console" | "tab" | "kept" | "apart" | "turning"

const TAB =
  "M50 0C72 0 86 16 86 38V104C86 126 72 142 50 142S14 126 14 104V38C14 16 28 0 50 0ZM50 20C38 20 32 28 32 40V52H68V40C68 28 62 20 50 20ZM50 78A11 11 0 1 0 50 100A11 11 0 1 0 50 78Z"

const moves = "origin-center transition-transform duration-500 motion-reduce:transition-none"

const outline = { fill: "none", stroke: "currentColor", strokeLinecap: "round", strokeLinejoin: "round" } as const

const SHAPES: Record<Art, (count: number) => ReactNode> = {
  can: () => (
    <g className={cn(moves, "-rotate-14 starting:-rotate-45")}>
      <g transform="translate(-60 -60) scale(9.2)" fillRule="evenodd">
        <path d={POPCAN_MARK_PATHS.rim} />
        <path d={POPCAN_MARK_PATHS.opening} transform="matrix(0.8 0 0 0.8 10 -0.288)" />
        <path d={POPCAN_MARK_PATHS.tab} />
      </g>
    </g>
  ),
  touch: () => (
    <g {...outline} strokeWidth="35">
      {[56, 128, 200, 272, 344].map((r, i) => (
        <path
          key={r}
          d={`M${400 - r} ${430 + r * 0.9}V430A${r} ${r} 0 0 1 ${400 + r} 430V${430 + r * (i % 2 ? 0.45 : 1.1)}`}
          className={cn(moves, "starting:scale-90")}
        />
      ))}
      <path d="M400 430V620" />
    </g>
  ),
  dots: (count) =>
    Array.from({ length: 12 }, (_, i) => (
      <circle
        key={i}
        cx={160 + (i % 4) * 160}
        cy={240 + Math.floor(i / 4) * 160}
        r="58"
        className="origin-center transition-transform duration-200 [transform-box:fill-box] motion-reduce:transition-none"
        style={{ transform: `scale(${i < count ? 1 : 0.42})` }}
      />
    )),
  key: (count) => (
    <g {...outline} strokeWidth="66" className={cn(moves, count >= 10 ? "-rotate-34" : "-rotate-24")}>
      <path d="M330 420A130 130 0 1 1 70 420A130 130 0 1 1 330 420H830M690 420V540M800 420V510" />
    </g>
  ),
  console: () => (
    <g {...outline} strokeWidth="76">
      <path d="M140 250L300 390L140 530M430 530H680" />
    </g>
  ),
  tab: () => (
    <g className={cn(moves, "rotate-18 starting:rotate-45")}>
      <path d={TAB} transform="translate(140 10) scale(5.3)" fillRule="evenodd" />
    </g>
  ),
  kept: () => (
    <g className={cn(moves, "-rotate-6 starting:-rotate-12")}>
      <path
        fillRule="evenodd"
        d="M170 150H630A90 90 0 0 1 720 240V500A90 90 0 0 1 630 590H390L240 720V590H170A90 90 0 0 1 80 500V240A90 90 0 0 1 170 150ZM210 268A28 28 0 0 0 210 324H590A28 28 0 0 0 590 268ZM210 412A28 28 0 0 0 210 468H440A28 28 0 0 0 440 412Z"
      />
    </g>
  ),
  apart: () => (
    <>
      <path d="M370 130A270 270 0 0 0 370 670Z" transform="translate(-40 36)" />
      <path d="M430 130A270 270 0 0 1 430 670Z" transform="translate(40 -36)" />
    </>
  ),
  turning: () => (
    <g className="origin-center motion-safe:animate-spin motion-safe:[animation-duration:9s]">
      <path d="M400 140A260 260 0 1 1 155 313" {...outline} strokeWidth="92" />
      <circle cx="238" cy="196" r="46" />
    </g>
  ),
}

/** The picture beside a question. It says nothing the words do not. */
export function ArtStage({ art, count = 0, off = false }: { art: Art; count?: number; off?: boolean }) {
  return (
    <div
      aria-hidden
      className={cn(
        "absolute inset-0 overflow-hidden lg:inset-3 lg:ms-0 lg:rounded-3xl",
        off ? "bg-surface-2 text-foreground" : "bg-brand text-brand-foreground",
      )}
    >
      <svg
        key={art}
        viewBox="0 0 800 800"
        preserveAspectRatio="xMidYMid slice"
        fill="currentColor"
        className="absolute inset-0 size-full overflow-visible"
      >
        <g opacity={off ? 0.09 : 0.14}>{SHAPES[art](count)}</g>
      </svg>
    </div>
  )
}
