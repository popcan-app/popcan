import { Empty } from "@popcan/ui"
import { t } from "../i18n"
import { PageShell } from "../shell/page-shell"
import { sectionOf, type SectionId } from "../shell/sections"

export function Planned({ section }: { section: SectionId }) {
  const Icon = sectionOf(section).icon
  return (
    <PageShell section={section}>
      <div className="grid h-full place-items-center p-6">
        <Empty icon={<Icon />} title={t(`shell.section.${section}`)} description={t("app.planned")} />
      </div>
    </PageShell>
  )
}
