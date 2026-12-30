import type { ServerAppLine } from "../../api/api.gen"
import { lineText } from "./model"

export function Notes({ title, lines }: { title: string; lines: readonly ServerAppLine[] }) {
  const said = [...new Set(lines.map(lineText))]
  if (said.length === 0) return null
  return (
    <details className="group min-w-0">
      <summary className="min-h-8 cursor-pointer py-1 text-sm font-medium max-md:min-h-11">
        {title} <span className="text-muted-foreground tabular-nums">{said.length}</span>
      </summary>
      <ul className="grid gap-1.5 py-2 text-sm text-muted-foreground">
        {said.map((text) => (
          <li key={text} className="[overflow-wrap:anywhere]">
            {text}
          </li>
        ))}
      </ul>
    </details>
  )
}
