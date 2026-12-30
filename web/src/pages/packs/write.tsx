import { t } from "../../i18n"
import { agentPath } from "../addresses"
import { Section } from "../server-apps/bits"
import { Group, OpenRow, Quiet } from "../settings/quiet"
import { skillPath } from "../skills-model"
import { CopyText, Goes } from "./parts"
import { SOURCES_PATH } from "./paths"

const CHECK = "popcan pack check my-packs/packs/my-pack"

const HOW = ["make", "settings", "try", "share"] as const
const RULES = ["says", "marks", "personal", "news"] as const
const OWN = ["repo", "source"] as const

/** What a person needs to know who makes a pack: with an agent, or by hand. */
export function Write() {
  return (
    <>
      <div className="grid justify-items-start gap-4">
        <Quiet>{t("packs.write.text")}</Quiet>
        <Goes to={agentPath(t("packs.write.prompt"))} variant="neutral">
          {t("packs.write.start")}
        </Goes>
      </div>
      <Section title={t("packs.write.do.title")}>
        <ol className="grid list-decimal gap-2.5 ps-5">
          {HOW.map((x) => (
            <li key={x} className="max-w-[62ch] ps-1">
              {t(`packs.write.do.${x}`)}
            </li>
          ))}
        </ol>
      </Section>
      <Section title={t("packs.write.rules.title")}>
        <ul className="grid list-disc gap-2.5 ps-5">
          {RULES.map((x) => (
            <li key={x} className="max-w-[62ch] ps-1">
              {t(`packs.write.rules.${x}`)}
            </li>
          ))}
        </ul>
      </Section>
      <Section title={t("packs.write.own.title")}>
        <div className="grid max-w-[62ch] min-w-0 gap-2.5">
          {OWN.map((x) => (
            <p key={x}>{t(`packs.write.own.${x}`)}</p>
          ))}
          <p>{t("packs.write.own.check")}</p>
          <CopyText text={CHECK} label={t("common.action.copy")} />
        </div>
      </Section>
      <Group>
        <OpenRow label={t("packs.write.skills")} href={skillPath("")} />
        <OpenRow label={t("packs.sources.title")} hint={t("packs.sources.hint")} href={SOURCES_PATH} />
      </Group>
    </>
  )
}
