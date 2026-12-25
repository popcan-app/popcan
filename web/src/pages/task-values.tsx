import { Button, IconButton, Input } from "@popcan/ui"
import { Plus, X } from "lucide-react"
import { useId, useRef } from "react"
import { t } from "../i18n"
import type { ValueRow } from "./task-values-model"

export function TaskValues({
  skill,
  rows,
  error,
  onChange,
}: {
  skill: string
  rows: readonly ValueRow[]
  error: string | undefined
  onChange: (rows: ValueRow[]) => void
}) {
  const title = useId()
  const add = useRef<HTMLButtonElement>(null)
  const fresh = useRef<number>(undefined)
  const set = (id: number, part: Partial<ValueRow>) => onChange(rows.map((r) => (r.id === id ? { ...r, ...part } : r)))
  return (
    <div role="group" aria-labelledby={title} className="grid min-w-0 gap-2">
      <div className="grid min-w-0 gap-0.5">
        <h3 id={title} className="text-sm font-medium">
          {t("tasks.values.title")}
        </h3>
        <p className="min-w-0 text-sm text-muted-foreground [overflow-wrap:anywhere]">
          {t("tasks.values.about", { skill })}
        </p>
      </div>
      {rows.length > 0 && (
        <div aria-hidden className="flex min-w-0 gap-2 text-xs text-muted-foreground">
          <span className="min-w-0 flex-1">{t("tasks.values.name")}</span>
          <span className="min-w-0 flex-1">{t("tasks.values.value")}</span>
          <span className="w-8 shrink-0 max-md:w-11" />
        </div>
      )}
      {rows.map((row, i) => (
        <div key={row.id} className="flex min-w-0 items-center gap-2">
          <Input
            ref={(el) => {
              if (el && fresh.current === row.id) {
                fresh.current = undefined
                el.focus()
              }
            }}
            aria-label={t("tasks.values.nameOf", { number: i + 1 })}
            className="min-w-0 flex-1 font-mono max-md:min-h-11"
            dir="ltr"
            autoCapitalize="none"
            autoComplete="off"
            spellCheck={false}
            value={row.name}
            onChange={(e) => set(row.id, { name: e.target.value })}
          />
          <Input
            aria-label={t("tasks.values.valueOf", { number: i + 1 })}
            className="min-w-0 flex-1 max-md:min-h-11"
            dir="auto"
            autoCapitalize="none"
            autoComplete="off"
            spellCheck={false}
            value={row.text}
            onChange={(e) => set(row.id, { text: e.target.value })}
          />
          <IconButton
            label={t("tasks.values.remove", { number: i + 1 })}
            className="shrink-0 max-md:size-11"
            onClick={() => {
              onChange(rows.filter((r) => r.id !== row.id))
              add.current?.focus()
            }}
          >
            <X aria-hidden />
          </IconButton>
        </div>
      ))}
      {error && (
        <p role="alert" className="min-w-0 text-sm text-danger [overflow-wrap:anywhere]">
          {error}
        </p>
      )}
      <Button
        ref={add}
        className="justify-self-start max-md:min-h-11"
        onClick={() => {
          const id = Math.max(-1, ...rows.map((r) => r.id)) + 1
          fresh.current = id
          onChange([...rows, { id, name: "", text: "" }])
        }}
      >
        <Plus aria-hidden />
        {t("tasks.values.add")}
      </Button>
      <p className="min-w-0 text-sm text-muted-foreground">{t("tasks.values.hint")}</p>
    </div>
  )
}
