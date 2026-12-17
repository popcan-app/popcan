import { AppHeader, Empty, LinkRow, LinkRowList, Panel } from "@popcan/ui"
import { ArrowUp } from "lucide-react"
import type { AppOverview } from "../../api/api.gen"
import { t } from "../../i18n"
import { kitProps } from "../../i18n/kit.gen"
import { navigate } from "../../lib/router"
import { appPath, LIST_PATH, nameOf, phoneTrouble } from "../apps-model"
import { AppFileInstall } from "./file"
import { Page, Title } from "./parts"

const upIcon = <ArrowUp />
const toList = { onClick: () => navigate(LIST_PATH) }

export function UpdatesPage({ overview }: { overview: AppOverview | undefined }) {
  const rows = (overview?.apps ?? []).filter((a) => a.update !== undefined)
  return (
    <>
      <AppHeader {...kitProps.appHeader} title={t("apps.updates.title")} back={toList} />
      <Page>
        {overview && rows.length === 0 ? (
          <Empty title={t("apps.empty.noUpdates")} description={t("apps.empty.noUpdatesText")} />
        ) : (
          <LinkRowList>
            {rows.map((a) => (
              <LinkRow
                key={a.app}
                icon={upIcon}
                iconTone="ok"
                label={nameOf(a)}
                description={t("apps.update.link", {
                  version: a.update?.versionName || String(a.update?.versionCode ?? ""),
                })}
                action={t("common.action.open")}
                href={appPath(a.app, "app")}
              />
            ))}
          </LinkRowList>
        )}
      </Page>
    </>
  )
}

export function InstallPage({ overview }: { overview: AppOverview | undefined }) {
  const live = overview && phoneTrouble(overview.phone) === undefined
  return (
    <>
      <AppHeader {...kitProps.appHeader} title={t("apps.install.title")} back={toList} />
      <Page>
        <Panel as="section" padding="lg" className="gap-3">
          <Title>{t("apps.install.file")}</Title>
          <AppFileInstall
            disabledReason={live ? undefined : t("apps.phone.notReady")}
            onInstalling={(app) => navigate(appPath(app))}
          />
        </Panel>
      </Page>
    </>
  )
}

export function StorePage() {
  return (
    <>
      <AppHeader
        {...kitProps.appHeader}
        title={t("apps.store.title")}
        back={{ always: true, onClick: () => navigate("/apps/install") }}
      />
      <Page>
        <Empty title={t("app.planned")} />
      </Page>
    </>
  )
}
