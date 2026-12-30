import { useEffect } from "react"
import { packsNotice, packsNoticeAgree } from "../../api/api.gen"
import { codeOf } from "../../api/problem"
import { t } from "../../i18n"
import { ErrorLine, useAct } from "../../lib/act"
import { held, useHeld } from "../../lib/held"
import { Dlg, DlgActions } from "../settings/quiet"

interface Asked {
  version: number
  answer: (yes: boolean) => void
}

const asked = held<Asked | undefined>(undefined, () => false)

const end = (yes: boolean) => {
  const now = asked.get()
  asked.change(() => undefined)
  now?.answer(yes)
}

/** Runs something that brings the work of others here. When the server wants the notice read first, it is shown, and a yes runs it again. Answers false without that yes. */
export async function afterNotice(run: () => Promise<unknown>): Promise<boolean> {
  try {
    await run()
    return true
  } catch (e) {
    if (codeOf(e) !== "notice") throw e
  }
  const { version } = await packsNotice()
  end(false)
  const yes = await new Promise<boolean>((answer) => asked.change(() => ({ version, answer })))
  if (yes) await run()
  return yes
}

const none = () => undefined

function Asks({ version }: { version: number }) {
  const { busy, error, act } = useAct(none)
  return (
    <Dlg
      sticky
      onClose={() => end(false)}
      title={t("packs.notice.title")}
      footer={
        <DlgActions
          onCancel={() => end(false)}
          label={t("packs.notice.agree")}
          busy={busy !== undefined}
          onDo={() => act("agree", () => packsNoticeAgree({ version }).then(() => end(true)))}
        />
      }
    >
      <div className="grid gap-3 text-base text-pretty">
        <p>{t("packs.notice.checks")}</p>
        <p>{t("packs.notice.risk")}</p>
        <p>{t("packs.notice.pictures")}</p>
      </div>
      <ErrorLine text={error} />
    </Dlg>
  )
}

/** Stands once on every page that can add something. */
export function NoticeDialog() {
  const now = useHeld(asked)
  useEffect(() => () => end(false), [])
  return now ? <Asks version={now.version} /> : null
}
