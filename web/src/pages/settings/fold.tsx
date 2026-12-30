import { cn } from "@popcan/ui"
import { ChevronDown } from "lucide-react"
import { useId, useState, type ReactNode } from "react"

/** Rows that stand closed until somebody wants them. */
export function Fold({ title, children }: { title: string; children: ReactNode }) {
  const [open, setOpen] = useState(false)
  const id = useId()
  return (
    <div className="min-w-0">
      <button
        type="button"
        aria-expanded={open}
        aria-controls={id}
        onClick={() => setOpen(!open)}
        className="flex min-h-13 w-full min-w-0 items-center gap-3 py-2.5 text-start text-sm font-medium focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring"
      >
        <span className="min-w-0 flex-1">{title}</span>
        <ChevronDown
          aria-hidden
          className={cn(
            "size-4 shrink-0 text-muted-foreground transition-transform motion-reduce:transition-none",
            open && "rotate-180",
          )}
        />
      </button>
      <div id={id} hidden={!open} className="divide-y divide-border border-t border-border">
        {open && children}
      </div>
    </div>
  )
}
