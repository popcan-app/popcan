import { Button, Empty } from "@popcan/ui"
import { t } from "../i18n"
import { navigate } from "../lib/router"
import { PageShell } from "../shell/page-shell"
import { sectionOf, type SectionId } from "../shell/sections"

export function NeedsIntegration({ section, what }: { section: SectionId; what: "mail" | "numbers" }) {
  const Icon = sectionOf(section).icon
  return (
    <PageShell section={section} subtitle={t(`app.external.${what}.subtitle`)}>
      <div className="grid h-full place-items-center p-6">
        <Empty
          icon={<Icon />}
          title={t("app.external.title")}
          description={t(`app.external.${what}.description`)}
          action={
            <Button size="sm" onClick={() => navigate("/support")}>
              {t("app.external.vote")}
            </Button>
          }
        />
      </div>
    </PageShell>
  )
}
