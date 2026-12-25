import { ChevronRight } from "lucide-react"
import { useId } from "react"
import { t } from "../../i18n"
import { Answer, Read } from "./parts"
import type { StepProps } from "./steps-start"

export function StashStep({ d, set, open, error }: StepProps & { error?: string }) {
  const id = useId()
  return (
    <>
      <p className="border-s-2 border-foreground ps-4 text-md leading-relaxed font-medium">
        {t("agreements.stashV1.warning")}
      </p>
      <div className="grid gap-2">
        <Answer
          type="checkbox"
          name="stash"
          title={t("agreements.stashV1.statement")}
          checked={d.stash}
          onChange={(stash) => set({ stash })}
          invalid={error ? id : undefined}
        />
        <p id={id} role="alert" className="text-base text-danger empty:hidden">
          {error}
        </p>
        <Read onClick={() => open("stash")}>{t("setup.stash.why")}</Read>
      </div>
    </>
  )
}

export interface Todo {
  title: string
  text: string
  to: () => void
}

export function TodoList({ label, items }: { label: string; items: readonly Todo[] }) {
  const id = useId()
  if (items.length === 0) return null
  return (
    <section aria-labelledby={id} className="min-w-0">
      <h2 id={id} className="pb-1 text-base font-medium text-muted-foreground">
        {label}
      </h2>
      <ul className="grid divide-y divide-border border-y border-border">
        {items.map(({ title, text, to }) => (
          <li key={title} className="min-w-0">
            <button
              type="button"
              onClick={to}
              className="group flex min-h-14 w-full min-w-0 items-center gap-4 py-2 text-start focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring"
            >
              <span className="min-w-0 flex-1">
                <span className="block text-title font-medium">{title}</span>
                <span className="block text-base leading-snug text-pretty text-muted-foreground">{text}</span>
              </span>
              <ChevronRight
                aria-hidden
                className="size-5 shrink-0 text-muted-foreground transition-transform group-hover:translate-x-0.5 motion-reduce:transition-none rtl:-scale-x-100"
              />
            </button>
          </li>
        ))}
      </ul>
    </section>
  )
}
