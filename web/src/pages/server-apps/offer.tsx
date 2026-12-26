import { Field, Input } from "@popcan/ui"
import { useId, useState } from "react"
import {
  serverAppsCheck,
  serverShelfGet,
  type ServerAppCheck,
  type ServerAppDetail,
  type ServerAppFiles,
  type ServerAppOffered,
} from "../../api/api.gen"
import { t } from "../../i18n"
import { bytes } from "../../lib/format"
import { navigate } from "../../lib/router"
import { useQuery } from "../../lib/use-query"
import { hard } from "../machines/model"
import { Act, Group, Row } from "../settings/quiet"
import { Lead, Notice, tried } from "./bits"
import { Wishes } from "./changes"
import { Read, Refusal } from "./failed"
import { install } from "./install"
import { askedOf, askText, firstPlace, roomFor } from "./model"
import { Opens, SecureAct } from "./opens"
import { serverAppPath } from "./paths"
import { Insides, Places } from "./review"
import { useServerNames } from "./servers"

const LACKS = {
  memory: "serverapps.offer.titleMissing",
  disk: "serverapps.offer.titleMissing",
  processor: "serverapps.offer.titleProcessor",
  secure: "serverapps.offer.titleSecure",
} as const

/** Why the app cannot be installed on any server now. */
function Lacks({ offer, lacks }: { offer: ServerAppOffered; lacks: keyof typeof LACKS | "broken" }) {
  if (lacks === "broken")
    return <Notice title={t("serverapps.offer.broken")}>{t("serverapps.offer.brokenText")}</Notice>
  return (
    <Notice title={t(LACKS[lacks])} end={lacks === "secure" && <SecureAct />}>
      {t(`serverapps.offer.missingText.${lacks}`, { need: bytes(lacks === "disk" ? offer.disk : offer.memory) })}
    </Notice>
  )
}

/** What has to be known before the button, and the button. */
function Install({
  files,
  detail,
  check,
  moved,
  onOther,
}: {
  files: ServerAppFiles
  detail?: ServerAppDetail
  check: ServerAppCheck
  moved: boolean
  onOther: (check: ServerAppCheck) => void
}) {
  const tick = useId()
  const [agreed, setAgreed] = useState(false)
  const [missed, setMissed] = useState(false)
  const [busy, setBusy] = useState(false)
  const [secrets, setSecrets] = useState<Record<string, string>>({})
  const [machine, setMachine] = useState(() => firstPlace(check.places))
  const { plan } = check
  if (!plan) return null
  const place = check.places.find((p) => p.machine === machine)
  const free = place?.room ?? check.room
  const room = roomFor(plan.memory, free.memory)
  const full = room === "full" || room === "none" || (place !== undefined && hard(place.problems) !== undefined)
  const asked = askedOf(check.secrets)
  const wants = plan.wishes.length > 0
  const start = () => {
    if (wants && !agreed) {
      setMissed(true)
      document.getElementById(tick)?.focus()
      return
    }
    setBusy(true)
    void tried(async () => {
      const other = await install({ check, files, detail, secrets, yes: wants && agreed, machine })
      if (other) onOther(other)
      else navigate(serverAppPath(check.app), true)
    }).then(() => setBusy(false))
  }
  return (
    <form
      className="grid min-w-0 gap-8"
      onSubmit={(e) => {
        e.preventDefault()
        if (!busy && !full) start()
      }}
    >
      {moved && <p role="alert">{t("serverapps.review.moved")}</p>}
      <Wishes
        wishes={plan.wishes}
        label={wants ? t("serverapps.review.allow") : undefined}
        tick={tick}
        agreed={agreed}
        missed={missed}
        onAgreed={setAgreed}
      />
      {asked.length > 0 && (
        <section aria-label={t("serverapps.offer.asks")} className="grid min-w-0 gap-4">
          <h2 className="text-title font-medium">{t("serverapps.offer.asks")}</h2>
          {asked.map((s) => (
            <Field key={s.name} label={askText(s)} description={t("serverapps.offer.asksHint")}>
              <Input
                type="password"
                autoComplete="off"
                value={secrets[s.name] ?? ""}
                onChange={(e) => setSecrets({ ...secrets, [s.name]: e.target.value })}
              />
            </Field>
          ))}
        </section>
      )}
      {check.places.length > 0 && <Places places={check.places} value={machine} onValue={setMachine} />}
      {full && !place && (
        <Notice title={t("serverapps.offer.titleMissing")}>
          {t("serverapps.offer.missingText.memory", { need: bytes(plan.memory) })}
        </Notice>
      )}
      <Act
        type="submit"
        variant="neutral"
        className="justify-self-start"
        loading={busy}
        disabled={full || asked.some((s) => !secrets[s.name])}
      >
        {t("serverapps.review.install")}
      </Act>
      <details className="min-w-0">
        <summary className="min-h-8 cursor-pointer py-1 text-sm font-medium max-md:min-h-11">
          {t("serverapps.offer.details")}
        </summary>
        <div className="grid min-w-0 gap-6 pt-4">
          <Insides check={check} plan={plan} files={files} free={free} />
        </div>
      </details>
    </form>
  )
}

function Ready({ offer, detail }: { offer: ServerAppOffered; detail?: ServerAppDetail }) {
  const [other, setOther] = useState<ServerAppCheck>()
  // What the owner chose before a first try that did not work.
  const own = detail && { override: detail.files.override, answers: detail.files.answers }
  const files = { ...offer.files, ...own }
  const q = useQuery(`server-offer-check:${offer.app}`, () => serverAppsCheck({ ...files, app: detail?.id }))
  const check = other ?? q.data
  if (check?.plan)
    return (
      <Install
        key={check.plan.hash}
        files={files}
        detail={detail}
        check={check}
        moved={other !== undefined}
        onOther={setOther}
      />
    )
  if (check || (q.error && !q.loading))
    return (
      <Notice
        title={t("serverapps.offer.failed")}
        end={
          <Act
            onClick={() => {
              setOther(undefined)
              q.reload()
            }}
          >
            {t("serverapps.job.again")}
          </Act>
        }
      >
        <Refusal error={q.error} other={t("serverapps.offer.failedText")} />
      </Notice>
    )
  return (
    <div className="flex flex-wrap items-center gap-3">
      <Act variant="neutral" loading>
        {t("serverapps.review.install")}
      </Act>
      <span role="status" className="text-sm text-muted-foreground">
        {t("serverapps.offer.ready")}
      </span>
    </div>
  )
}

/** A checked app before it is installed: what it is, what it takes, and one button. */
export function Offer({ offer, detail }: { offer: ServerAppOffered; detail?: ServerAppDetail }) {
  const { several } = useServerNames()
  const { missing } = offer
  const lacks = offer.broken ? "broken" : missing.includes("secure") ? "secure" : several ? undefined : missing[0]
  return (
    <>
      <Lead title={offer.title}>
        <p>{offer.text}</p>
        <p className="text-sm">{t("serverapps.offer.checked")}</p>
      </Lead>
      {lacks && <Lacks offer={offer} lacks={lacks} />}
      <Group title={t("serverapps.offer.about")}>
        <Row label={t("serverapps.offer.download")} value={bytes(offer.download)} />
        {lacks !== "secure" && <Opens secure={offer.secure} />}
        {offer.shared.map((name) => (
          <Row
            key={name}
            label={t("serverapps.offer.folder")}
            value={name === "." ? t("serverapps.offer.folderAll") : t("serverapps.offer.folderIs", { name })}
            hint={t("serverapps.offer.folderHint")}
          />
        ))}
      </Group>
      {!lacks && <Ready offer={offer} detail={detail} />}
    </>
  )
}

export function OfferPage({ app, detail }: { app: string; detail?: ServerAppDetail }) {
  const q = useQuery(`server-offer:${app}`, () => serverShelfGet({ app }))
  return (
    <Read q={q}>
      {(offer) =>
        offer.kept ? (
          <Notice
            title={t("serverapps.offer.keptTitle")}
            end={<Act onClick={() => navigate(serverAppPath(app, "change"), true)}>{t("serverapps.review.again")}</Act>}
          >
            {t("serverapps.offer.keptText")}
          </Notice>
        ) : offer.installed && !detail ? (
          <Notice
            title={t("serverapps.offer.have")}
            end={<Act onClick={() => navigate(serverAppPath(app), true)}>{t("serverapps.offer.toApp")}</Act>}
          />
        ) : (
          <Offer offer={offer} detail={detail} />
        )
      }
    </Read>
  )
}
