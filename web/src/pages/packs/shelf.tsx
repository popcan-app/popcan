import type { PackRow } from "../../api/api.gen"
import { t } from "../../i18n"
import { Section } from "../server-apps/bits"
import { Group, OpenRow } from "../settings/quiet"
import { findPacks, isHere, ofServer } from "./model"
import { PackItems } from "./parts"
import { PACKS_PATH, packPath, packsPath, SOURCES_PATH } from "./paths"

const FEW = 6

/** The packs the shop of server apps shows beside its own: those for the phone, and those of the owner's places. */
export function packsBeside(rows: readonly PackRow[], query: string): PackRow[] {
  return findPacks(rows, query).filter((r) => !ofServer(r) || r.mark !== "checked")
}

export function PacksOnShelf({ rows, query }: { rows: readonly PackRow[]; query: string }) {
  const front = query.trim() === ""
  const phone = rows.filter((r) => !ofServer(r))
  const parts = [
    { id: "phone", text: t("packs.list.phoneText"), rows: phone },
    { id: "other", text: undefined, rows: rows.filter(ofServer) },
  ] as const
  return (
    <>
      {parts.map(
        (p) =>
          p.rows.length > 0 && (
            <Section key={p.id} title={t(`packs.list.${p.id}`)} text={front ? p.text : undefined}>
              <PackItems label={t(`packs.list.${p.id}`)} rows={front ? p.rows.slice(0, FEW) : p.rows} />
            </Section>
          ),
      )}
      <Group>
        <OpenRow label={t("packs.list.all")} href={front ? PACKS_PATH : packsPath(query)} />
      </Group>
    </>
  )
}

/** New versions of packs, and the way to where packs come from. */
export function PackUpdates({ rows }: { rows: readonly PackRow[] }) {
  const waiting = rows.filter((r) => isHere(r) && r.waiting !== undefined)
  return (
    <Group title={waiting.length > 0 ? t("packs.updates.title") : t("packs.title")}>
      {waiting.map((r) => (
        <OpenRow
          key={`${r.source}/${r.header.id}`}
          label={t("packs.updates.item", { name: r.header.name, version: r.waiting ?? 0 })}
          hint={t("packs.updates.from", { source: r.sourceName })}
          href={packPath(r.source, r.header.id)}
        />
      ))}
      <OpenRow label={t("packs.sources.title")} hint={t("packs.sources.hint")} href={SOURCES_PATH} />
    </Group>
  )
}
