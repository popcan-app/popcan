import { cn, Tag } from "@popcan/ui"
import { useState } from "react"
import type { Can, PackNote, PackView } from "../../api/api.gen"
import { t } from "../../i18n"
import { wishText } from "../server-apps/model"
import { Notice } from "../server-apps/bits"
import { serverAppPath } from "../server-apps/paths"
import { Act } from "../settings/quiet"
import { usePhoneApps } from "../stash/apps"
import { canText, noteText, RISKY } from "./model"
import { Goes } from "./parts"

const MANY = 12
const NONE: NonNullable<PackView["wishes"]> = []

/** What the code can do, as Popcan read it, the gravest first. */
export function WhatItCan({
  can,
  wishes = NONE,
  update = false,
  hint,
}: {
  can: Pick<Can, "lines">
  wishes?: PackView["wishes"]
  update?: boolean
  hint?: string
}) {
  const { nameOf } = usePhoneApps()
  const [all, setAll] = useState(false)
  const title = t(update ? "packs.can.updateTitle" : "packs.can.title")
  const fresh = can.lines.filter((l) => l.new).length
  const must = can.lines.filter((l) => l.new || RISKY.has(l.kind)).length
  const shown = all ? can.lines : can.lines.slice(0, Math.max(MANY, must))
  const nothing = can.lines.length === 0 && wishes.length === 0
  return (
    <section aria-label={title} className="grid min-w-0 gap-3">
      <div className="grid gap-1">
        <h2 className="text-title font-medium">{title}</h2>
        <p className="max-w-[62ch] text-sm text-muted-foreground">{hint ?? t("packs.can.hint")}</p>
      </div>
      {update && fresh === 0 && wishes.length === 0 && <p className="font-medium">{t("packs.can.nothingNew")}</p>}
      {nothing && !update && <p>{t("packs.can.nothing")}</p>}
      {shown.length > 0 && (
        <ul className="grid list-disc gap-1.5 ps-5">
          {shown.map((l) => (
            <li
              key={`${l.kind}:${l.what}:${l.to ?? ""}`}
              className={cn("[overflow-wrap:anywhere]", RISKY.has(l.kind) && "font-medium")}
            >
              <span dir="auto">{canText(l, nameOf)}</span>
              {l.new && (
                <Tag tone="warn" className="ms-2">
                  {t("packs.can.new")}
                </Tag>
              )}
            </li>
          ))}
        </ul>
      )}
      {shown.length < can.lines.length && (
        <Act className="justify-self-start" onClick={() => setAll(true)}>
          {t("packs.can.all", { count: can.lines.length })}
        </Act>
      )}
      {wishes.length > 0 && (
        <div className="grid gap-1.5">
          <h3 className="text-sm font-medium">{t("packs.can.server")}</h3>
          <ul className="grid list-disc gap-1.5 ps-5">
            {wishes.map((w) => (
              <li key={`${w.code}:${w.service}:${w.subject}`} className="[overflow-wrap:anywhere]">
                {wishText(w)}
              </li>
            ))}
          </ul>
        </div>
      )}
    </section>
  )
}

const LOUD: ReadonlySet<PackNote["code"]> = new Set(["image", "override"])

/** What the owner should know before the yes, without a question. */
export function Notes({ v }: { v: PackView }) {
  const notes = v.notes ?? []
  const quiet = notes.filter((n) => !LOUD.has(n.code))
  return (
    <>
      {notes
        .filter((n) => LOUD.has(n.code))
        .map((n) => (
          <Notice
            key={`${n.code}:${n.what ?? ""}`}
            title={noteText(n)}
            end={
              n.code === "override" && (
                <Goes to={serverAppPath(v.header.id, "file")}>{t("packs.note.overrideEdit")}</Goes>
              )
            }
          >
            {n.code === "override" && t("packs.note.overrideText")}
          </Notice>
        ))}
      {quiet.length > 0 && (
        <ul className="grid gap-1 text-sm text-muted-foreground">
          {quiet.map((n) => (
            <li key={`${n.code}:${n.what ?? ""}`} dir="auto" className="[overflow-wrap:anywhere]">
              {noteText(n)}
            </li>
          ))}
        </ul>
      )}
    </>
  )
}
