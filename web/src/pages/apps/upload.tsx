import { AppHeader } from "@popcan/ui"
import type { AppOverview } from "../../api/api.gen"
import { t } from "../../i18n"
import { kitProps } from "../../i18n/kit.gen"
import { appPath, phoneTrouble } from "../apps-model"
import { AppFileInstall } from "./file"
import { Page, PhoneNotice, useGoOn } from "./parts"

export function UploadPage({
  overview,
  onBack,
  reload,
}: {
  overview: AppOverview | undefined
  onBack: () => void
  reload: () => void
}) {
  const goOn = useGoOn()
  const live = overview && phoneTrouble(overview.phone) === undefined
  return (
    <>
      <AppHeader {...kitProps.appHeader} title={t("apps.add.file")} back={{ always: true, onClick: onBack }} />
      <Page>
        {overview ? (
          <PhoneNotice phone={overview.phone} text={t("apps.install.fileNeedsPhone")} reload={reload} />
        ) : null}
        <AppFileInstall
          disabledReason={live ? undefined : t("apps.phone.notReady")}
          onInstalling={(app) => {
            reload()
            goOn(appPath(app))
          }}
        />
      </Page>
    </>
  )
}
