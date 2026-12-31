import { useId, useState } from "react"
import {
  serverAppsUpdate,
  serverAppsVersions,
  serverAppsVersionsAlone,
  serverAppsVersionsLook,
  type ServerAppDetail,
  type ServerAppPlan,
  type ServerAppVersions,
} from "../../api/api.gen"
import { codeOf } from "../../api/problem"
import { t } from "../../i18n"
import { navigate } from "../../lib/router"
import { useNow } from "../../lib/use-now"
import { useQuery } from "../../lib/use-query"
import { usePackOf } from "../packs/links"
import { Goes } from "../packs/parts"
import { packPath } from "../packs/paths"
import { Act, Flip, Group, Row } from "../settings/quiet"
import { saidWhen } from "../settings/said"
import { Lead, Notice, tried } from "./bits"
import { Changes, Wishes } from "./changes"
import { Read } from "./failed"
import { needsTick, versionText, works } from "./model"
import { serverAppPath, type Part } from "./paths"

const HOW = ["copy", "closed", "back", "week"] as const

function Update({
  detail,
  plan,
  reload,
  onStale,
}: {
  detail: ServerAppDetail
  plan: ServerAppPlan
  reload: () => void
  onStale: () => void
}) {
  const tick = useId()
  const [agreed, setAgreed] = useState(false)
  const [missed, setMissed] = useState(false)
  const [busy, setBusy] = useState(false)
  const more = plan.changes.some(needsTick)
  const update = () => {
    if (more && !agreed) {
      setMissed(true)
      document.getElementById(tick)?.focus()
      return
    }
    setBusy(true)
    void tried(async () => {
      try {
        await serverAppsUpdate({ app: detail.id }, { plan: plan.hash, ...(more && { yes: true }) })
      } catch (e) {
        if (codeOf(e) === "changed") onStale()
        throw e
      }
      reload()
      navigate(serverAppPath(detail.id), true)
    }).then(() => setBusy(false))
  }
  return (
    <>
      <Changes changes={plan.changes} />
      <Wishes
        wishes={more ? plan.wishes : []}
        label={more ? t("serverapps.review.allowChanges") : undefined}
        tick={tick}
        agreed={agreed}
        missed={missed}
        onAgreed={setAgreed}
      />
      <section aria-label={t("serverapps.version.how.title")} className="grid min-w-0 gap-2">
        <h2 className="text-title font-medium">{t("serverapps.version.how.title")}</h2>
        <ol className="grid max-w-[68ch] list-decimal gap-1.5 ps-5 text-sm">
          {HOW.map((id) => (
            <li key={id}>{t(`serverapps.version.how.${id}`)}</li>
          ))}
        </ol>
      </section>
      <Act
        variant="neutral"
        className="justify-self-start"
        loading={busy}
        disabled={works(detail.job) || detail.state === "removed"}
        onClick={update}
      >
        {t("serverapps.version.do")}
      </Act>
    </>
  )
}

/** Where a version that does not fit is made to. */
const PLACES: Readonly<Record<string, Part>> = { parts: "include" }

function Misfit({ app, misfit }: { app: string; misfit: NonNullable<ServerAppVersions["misfit"]> }) {
  const row = usePackOf(app)
  const place = PLACES[misfit] ?? "file"
  return (
    <Notice
      title={t(`serverapps.version.misfit.${misfit}`)}
      end={
        misfit === "file" && row ? (
          <Goes to={packPath(row.source, app)}>{t("serverapps.version.misfit.pack")}</Goes>
        ) : (
          <Goes to={serverAppPath(app, place)}>
            {t(place === "include" ? "serverapps.version.misfit.choose" : "serverapps.version.misfit.edit")}
          </Goes>
        )
      }
    >
      {t(`serverapps.version.misfit.${misfit}Text`)}
    </Notice>
  )
}

function Found({
  detail,
  found,
  reload,
  onFound,
}: {
  detail: ServerAppDetail
  found: ServerAppVersions
  reload: () => void
  onFound: (v: ServerAppVersions) => void
}) {
  const now = useNow(60_000)
  const [busy, setBusy] = useState(false)
  const { versions, plan } = found
  const { alone, misfit } = found
  const looked = Math.max(0, ...versions.map((v) => v.looked))
  const known = versions.length > 0 && versions.every((v) => !v.code)
  const title = detail.title || detail.id
  const look = () => {
    setBusy(true)
    void tried(() => serverAppsVersionsLook({ app: detail.id }).then(onFound)).then(() => setBusy(false))
  }
  return (
    <>
      <Lead
        title={
          plan
            ? t("serverapps.version.titleNew", { title })
            : known
              ? t("serverapps.version.titleNone", { title })
              : t("serverapps.version.titleUnknown")
        }
        end={
          <Act loading={busy} onClick={look}>
            {t("serverapps.version.look")}
          </Act>
        }
      >
        <p>
          {looked > 0 ? t("serverapps.version.looked", { when: saidWhen(looked, now) }) : t("serverapps.version.never")}
        </p>
      </Lead>
      {versions.length > 0 && (
        <Group title={t("serverapps.version.parts")}>
          {versions.map((v) => (
            <Row key={v.service} label={v.service} hint={versionText(v)}>
              {v.notes && (
                <Act asChild>
                  <a
                    href={v.notes}
                    target="_blank"
                    rel="noreferrer"
                    aria-label={t("serverapps.version.notesFor", { name: v.service })}
                  >
                    {t("serverapps.version.notes")}
                  </a>
                </Act>
              )}
            </Row>
          ))}
        </Group>
      )}
      {misfit && <Misfit app={detail.id} misfit={misfit} />}
      {plan && <Update key={plan.hash} detail={detail} plan={plan} reload={reload} onStale={look} />}
      <Group>
        <Flip
          label={t("serverapps.version.alone.label")}
          hint={t("serverapps.version.alone.hint")}
          checked={alone}
          onChange={(on) => void tried(() => serverAppsVersionsAlone({ app: detail.id }, { alone: on }).then(onFound))}
        />
      </Group>
    </>
  )
}

export function AppVersions({ detail, reload }: { detail: ServerAppDetail; reload: () => void }) {
  const [found, setFound] = useState<ServerAppVersions>()
  const q = useQuery(`server-app-versions:${detail.id}`, () => serverAppsVersions({ app: detail.id }))
  return <Read q={q}>{(v) => <Found detail={detail} found={found ?? v} reload={reload} onFound={setFound} />}</Read>
}
