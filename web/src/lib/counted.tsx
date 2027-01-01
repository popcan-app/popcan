import { exactCount, shortCount } from "./format"

type Say = (n: (count: number) => string) => string

/** Words with large counts in them: short to see, whole in the tooltip and for screen readers. */
export function Counted({ of }: { of: number | Say }) {
  const say: Say = typeof of === "number" ? (n) => n(of) : of
  const short = say(shortCount)
  const exact = say(exactCount)
  if (short === exact) return short
  return (
    <span className="relative" title={exact}>
      <span aria-hidden>{short}</span>
      <span className="sr-only">{exact}</span>
    </span>
  )
}
