import { createContext, use, useMemo, useState, type ReactNode } from "react"
import {
  agentChatCancel,
  serverAppsCheck,
  serverAppsGet,
  serverShelfGet,
  serverShelfMoreGet,
  type Chat,
  type ServerAppDetail,
  type ServerAppSetup,
} from "../../api/api.gen"
import { ApiError } from "../../api/request"
import { t } from "../../i18n"
import { useQuery } from "../../lib/use-query"
import { Act } from "../settings/quiet"
import { Icon, tried } from "./bits"
import { install } from "./install"
import { wishText } from "./model"
import { OpenApp } from "./open"
import { OwnDiff } from "./own-diff"
import { offerPath, serverAppPath } from "./paths"
import { Goes, SetupDot, SetupFound, useAgain, useBegin, useSetup } from "./setup"
import { isPlainYes, pressText, setupWords, stateText, whyText } from "./setup-model"

interface About {
  title: string
  iconPath?: string
  path: string
  detail?: ServerAppDetail
}

const missing = (e: unknown): undefined => {
  if (e instanceof ApiError && e.status === 404) return undefined
  throw e
}

/** An app that is not installed yet has no page of its own but the one of its list. */
async function aboutOf(app: string): Promise<About | undefined> {
  const detail = await serverAppsGet({ app }).catch(missing)
  if (detail) return { title: detail.title || app, iconPath: detail.iconPath, path: serverAppPath(app), detail }
  const offer = (await serverShelfGet({ app }).catch(missing)) ?? (await serverShelfMoreGet({ app }).catch(missing))
  return offer && { title: offer.title, iconPath: offer.iconPath, path: offerPath(app, offer.checked) }
}

interface Here {
  app: string
  about: About | undefined
  /** Absent when the setup of the app went on in another chat */
  s: ServerAppSetup | undefined
  reload: () => void
}

const SetupHere = createContext<Here | undefined>(undefined)

/** What the parts of a chat that sets an app up share. Every other chat passes through. */
export function SetupChat({ chat, mark, children }: { chat: Chat | undefined; mark: string; children: ReactNode }) {
  const app = chat?.source === "app" ? chat.app : undefined
  const setup = useSetup(app, mark)
  const s = setup.data?.chat === chat?.id ? setup.data : undefined
  const looked = useQuery(`setup-about:${app ?? ""}`, () => (app ? aboutOf(app) : Promise.resolve(undefined)))
  useAgain(`${s?.state}:${s?.plan}`, looked.reload)
  const about = looked.data
  const { reload } = setup
  const here = useMemo(() => (app ? { app, about, s, reload } : undefined), [app, about, s, reload])
  return <SetupHere value={here}>{children}</SetupHere>
}

/** Over the messages: which app this chat sets up and how far it is. */
export function SetupStrip() {
  const here = use(SetupHere)
  return here && <Strip {...here} />
}

function Strip({ app, about, s, reload }: Here) {
  const { busy, begin } = useBegin(app, s?.chat, reload)
  const chat = s?.chat
  const title = about?.title ?? app
  const why = s && whyText(s)
  return (
    <section
      role="group"
      aria-label={setupWords.strip(title)}
      className="mx-auto flex w-full max-w-180 min-w-0 shrink-0 flex-wrap items-center gap-x-3 gap-y-2 px-4.5 pt-3 max-md:px-3"
    >
      <Icon app={{ title, iconPath: about?.iconPath }} className="size-9" />
      <div className="grid min-w-0 flex-1 basis-40 gap-px">
        <p className="truncate text-sm font-medium">
          <bdi>{setupWords.strip(title)}</bdi>
        </p>
        <p role="status" className="flex min-w-0 items-center gap-1.5 text-xs text-muted-foreground">
          {s && s.state !== "none" && (
            <>
              <SetupDot s={s} />
              <span className="min-w-0">{[stateText(s), why].filter(Boolean).join(". ")}</span>
            </>
          )}
        </p>
      </div>
      {s?.state === "stopped" && s.can && (
        <Act loading={busy} onClick={() => begin()}>
          {pressText(s)}
        </Act>
      )}
      {s?.state === "working" && chat && (
        <Act variant="quiet" onClick={() => void tried(() => agentChatCancel({ id: chat })).then(reload)}>
          {setupWords.stop()}
        </Act>
      )}
      {about && <Goes to={about.path}>{setupWords.openPage()}</Goes>}
    </section>
  )
}

/** The plan that waits for the owner: one press when there is nothing to type, choose or tick, else its page. */
export function SetupYes() {
  const here = use(SetupHere)
  if (here?.s?.state !== "waits" || !here.s.plan) return null
  return (
    <Yes
      key={here.s.plan}
      app={here.app}
      hash={here.s.plan}
      title={here.about?.title ?? here.app}
      reload={here.reload}
    />
  )
}

function Yes({ app, hash, title, reload }: { app: string; hash: string; title: string; reload: () => void }) {
  const [busy, setBusy] = useState(false)
  const q = useQuery(`setup-plan:${app}:${hash}`, async () => {
    const detail = await serverAppsGet({ app })
    return { detail, check: await serverAppsCheck({ ...detail.files, app }) }
  })
  if (!q.data && !q.error) return null
  const { detail, check } = q.data ?? {}
  const plain = detail && check && isPlainYes(detail, check, hash)
  const wishes = plain ? (check.plan?.wishes ?? []) : []
  const name = t(detail?.plan ? "serverapps.setup.yes.changes" : "serverapps.setup.yes.title", { title })
  const agree = () => {
    if (!detail || !check) return
    setBusy(true)
    void tried(async () => {
      if (await install({ check, files: detail.files, detail, secrets: {}, yes: wishes.length > 0, machine: "" }))
        q.reload()
    }).then(() => {
      setBusy(false)
      reload()
    })
  }
  return (
    <section role="group" aria-label={name} className="grid min-w-0 gap-3 rounded-2xl border border-border p-4">
      <div className="grid min-w-0 gap-1">
        <p role="status" className="font-medium [overflow-wrap:anywhere]">
          {name}
        </p>
        <p className="text-sm text-muted-foreground">
          {t(plain ? "serverapps.setup.yes.text" : "serverapps.setup.yes.review")}
        </p>
      </div>
      {wishes.length > 0 && (
        <div className="grid min-w-0 gap-1 text-sm">
          <p>{t("serverapps.offer.allows")}</p>
          <ul className="grid list-disc gap-1 ps-4 text-muted-foreground">
            {wishes.map((w) => (
              <li key={`${w.code}:${w.service}:${w.subject}`} className="[overflow-wrap:anywhere]">
                {wishText(w)}
              </li>
            ))}
          </ul>
        </div>
      )}
      {check && check.parts.length > 0 && detail?.checked !== "checked" && (
        <div className="grid min-w-0 gap-1 text-sm">
          <p>{t("serverapps.setup.yes.runs")}</p>
          <ul className="grid list-disc gap-1 ps-4 text-muted-foreground">
            {check.parts.map((p) => (
              <li key={p.name} className="[overflow-wrap:anywhere]">
                <bdi dir="ltr">{p.image}</bdi>
              </li>
            ))}
          </ul>
        </div>
      )}
      {detail?.draft && <OwnDiff app={app} hash={detail.draft.hash} fresh={detail.plan === ""} />}
      <div className="flex min-w-0 flex-wrap gap-2">
        {plain && (
          <Act variant="neutral" loading={busy} onClick={agree}>
            {t("serverapps.review.install")}
          </Act>
        )}
        <Goes variant={plain ? "ghost" : "neutral"} to={serverAppPath(app, "change")}>
          {setupWords.lookAtPlan()}
        </Goes>
      </div>
    </section>
  )
}

/** What the chat ends with: what works, what does not, what is left, and where to go. */
export function SetupEnd() {
  const here = use(SetupHere)
  if (!here) return null
  const { app, about, s } = here
  const title = about?.title ?? app
  return (
    <div className="grid min-w-0 gap-6 py-3">
      {s && <SetupFound app={{ title }} s={s} />}
      {about?.detail && (
        <nav aria-label={t("serverapps.setup.links", { title })} className="flex min-w-0 flex-wrap gap-2">
          <OpenApp app={about.detail} variant="neutral" label={t("serverapps.shop.open", { title })} />
          <Goes to={serverAppPath(app, "copies")}>{t("serverapps.setup.toBackups")}</Goes>
          <Goes to={serverAppPath(app, "settings")}>{t("serverapps.setup.toSettings")}</Goes>
        </nav>
      )}
    </div>
  )
}
