import { KeyValueGrid } from "@popcan/ui"
import type { PackView } from "../../api/api.gen"
import { t } from "../../i18n"
import { isWeb } from "../../lib/open-app"
import { Out, Section } from "../server-apps/bits"
import { usePhoneApps } from "../stash/apps"
import { authorNames, languageName } from "./model"

const siteOf = (url: string) => url.replace(/^https?:\/\//, "").replace(/\/$/, "")

const fromLine = (what: string, licence: string) => t("packs.about.fromLine", { what, licence })

/** Who made it, from what, and with which app it was tried. */
export function About({ v }: { v: PackView }) {
  const { nameOf } = usePhoneApps()
  const { header: h } = v
  const tried = h.app?.tried ?? []
  const items = [
    { label: t("packs.about.authors"), value: <bdi>{authorNames(h.authors)}</bdi> },
    { label: t("packs.about.version"), value: String(h.version) },
    ...(v.sourceName ? [{ label: t("packs.about.source"), value: <bdi>{v.sourceName}</bdi> }] : []),
    ...(h.app ? [{ label: t("packs.about.package"), value: <bdi>{nameOf(h.app.package)}</bdi> }] : []),
    ...(tried.length > 0
      ? [
          {
            label: t("packs.tried.title"),
            value: tried
              .map((x) => t("packs.tried.one", { version: x.version, language: languageName(x.language) }))
              .join("; "),
          },
        ]
      : []),
    { label: t("packs.about.licence"), value: h.licence || t("packs.about.licenceNone") },
    ...(h.from && h.from.length > 0
      ? [
          {
            label: t("packs.about.from"),
            value: (
              <ul className="grid gap-1">
                {h.from.map((f) => (
                  <li key={f.address + f.what}>
                    {isWeb(f.address) ? (
                      <Out href={f.address}>{fromLine(f.what || siteOf(f.address), f.licence)}</Out>
                    ) : (
                      fromLine(f.what, f.licence)
                    )}
                  </li>
                ))}
              </ul>
            ),
          },
        ]
      : []),
  ]
  return (
    <Section title={t("packs.about.title")}>
      <KeyValueGrid layout="rows" items={items} className="gap-y-3 text-base" />
    </Section>
  )
}
