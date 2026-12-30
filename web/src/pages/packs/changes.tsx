import { DiffView, RadioGroup, RadioGroupItem } from "@popcan/ui"
import { useState } from "react"
import type { PackChange, PackView } from "../../api/api.gen"
import { packText } from "../../api/pack-files"
import { t } from "../../i18n"
import { kitProps } from "../../i18n/kit.gen"
import { Loaded } from "../../lib/loaded"
import { useQuery } from "../../lib/use-query"
import { Act } from "../settings/quiet"
import { reviewDiff } from "../skills-model"
import { authorNames, conflictsOf, conflictText, fileName, undecided, type Choice, type Choices } from "./model"

const CHOICES = { mine: "mine", new: "new", join: "joined" } as const satisfies Record<string, Choice>

function Compare({ v, path }: { v: PackView; path: string }) {
  const at = `files/${path}`
  const q = useQuery(`pack-compare:${v.source}:${v.header.id}:${v.digest}:${path}`, async () => {
    const [mine, next] = await Promise.all([
      packText(v.source, v.header.id, at, "mine"),
      packText(v.source, v.header.id, at),
    ])
    return { before: mine ?? "", after: next ?? "" }
  })
  return (
    <Loaded q={q}>
      {(sides) => {
        const { lines } = reviewDiff(sides)
        if (sides.before === sides.after) return <p className="text-sm">{t("packs.changes.same")}</p>
        return (
          <div className="grid min-w-0 gap-2">
            <p className="text-sm text-muted-foreground">{t("packs.changes.compareText")}</p>
            <DiffView {...kitProps.diffView} label={path} lines={lines} mode="unified" wrap maxHeight="lg" words />
          </div>
        )
      }}
    </Loaded>
  )
}

function Conflict({
  v,
  change: c,
  busy,
  onChoose,
}: {
  v: PackView
  change: PackChange
  busy: boolean
  onChoose: (choice: Choice) => void
}) {
  const [open, setOpen] = useState(false)
  const says = conflictText(c, authorNames(v.header.authors))
  return (
    <li className="grid min-w-0 gap-2.5 py-4">
      <p className="font-medium [overflow-wrap:anywhere]">{says}</p>
      <RadioGroup
        variant="row"
        aria-label={says}
        value={c.choice || ""}
        disabled={busy}
        onValueChange={(next) => onChoose(next as Choice)}
      >
        {(c.offers ?? []).map((o) => (
          <RadioGroupItem key={o} value={CHOICES[o]} label={t(`packs.changes.${CHOICES[o]}`)} />
        ))}
      </RadioGroup>
      {c.why !== "folder-dropped" && (
        <details className="min-w-0" onToggle={(e) => setOpen(e.currentTarget.open)}>
          <summary className="min-h-8 cursor-pointer py-1 text-sm max-md:min-h-11">
            {t("packs.changes.compare")}
            <span className="sr-only">, {fileName(c.path)}</span>
          </summary>
          {open && <Compare v={v} path={c.path} />}
        </details>
      )}
    </li>
  )
}

/** What the owner changed, and the files both sides changed with their answers. */
export function Decide({
  v,
  busy,
  onChoose,
  onJoin,
}: {
  v: PackView
  busy: boolean
  onChoose: (choices: Choices) => void
  onJoin: () => void
}) {
  const conflicts = conflictsOf(v)
  const mine = (v.changes ?? []).filter((c) => c.mine)
  if (mine.length === 0 && conflicts.length === 0) return null
  const open = undecided(v)
  const all = (choice: "mine" | "new") =>
    conflicts.every((c) => c.offers?.includes(choice)) && (
      <Act disabled={busy} onClick={() => onChoose(Object.fromEntries(conflicts.map((c) => [c.path, choice])))}>
        {t(choice === "mine" ? "packs.changes.allMine" : "packs.changes.allNew")}
      </Act>
    )
  return (
    <section aria-label={t("packs.changes.title")} className="grid min-w-0 gap-3">
      <h2 className="text-title font-medium">{t("packs.changes.title")}</h2>
      {conflicts.length === 0 ? (
        <div className="grid gap-1">
          <p>
            {t("packs.changes.count", { count: mine.length })}
            {v.waiting !== undefined && <>. {t("packs.changes.stay")}.</>}
          </p>
          <p className="text-sm text-muted-foreground [overflow-wrap:anywhere]" dir="auto">
            {mine.map((c) => fileName(c.path)).join(", ")}
          </p>
        </div>
      ) : (
        <>
          <p role="status">
            {open > 0 ? t("packs.changes.ask", { count: open }) : t("packs.changes.decided")}{" "}
            <span className="text-muted-foreground">{open > 0 && t("packs.changes.askText")}</span>
          </p>
          {conflicts.length > 1 && (
            <div className="flex flex-wrap gap-2">
              {all("mine")}
              {all("new")}
            </div>
          )}
          <ul className="grid min-w-0 divide-y divide-border border-y border-border">
            {conflicts.map((c) => (
              <Conflict
                key={c.path}
                v={v}
                change={c}
                busy={busy}
                onChoose={(choice) => onChoose({ [c.path]: choice })}
              />
            ))}
          </ul>
          {conflicts.some((c) => c.offers?.includes("join")) && (
            <div className="grid justify-items-start gap-2">
              <p className="max-w-[62ch] text-sm text-muted-foreground">{t("packs.changes.joinText")}</p>
              <Act disabled={busy} onClick={onJoin}>
                {t("packs.changes.join")}
              </Act>
            </div>
          )}
        </>
      )}
    </section>
  )
}
