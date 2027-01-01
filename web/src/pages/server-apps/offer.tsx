import { Field, Input } from "@popcan/ui"
import { useEffect, useId, useState } from "react"
import {
  serverAppsCheck,
  serverShelfGet,
  serverShelfMoreGet,
  type ServerAppCheck,
  type ServerAppDetail,
  type ServerAppMoreOffered,
  type ServerAppOffered,
  type ServerAppPlan,
} from "../../api/api.gen"
import { codeOf } from "../../api/problem"
import { t } from "../../i18n"
import { bytes } from "../../lib/format"
import { followLink, navigate } from "../../lib/router"
import { useQuery } from "../../lib/use-query"
import { hard } from "../machines/model"
import { afterNotice } from "../packs/notice"
import { COMMUNITY, packPath } from "../packs/paths"
import { Act, Group, OpenRow, Row } from "../settings/quiet"
import { Checked, Notice, Out, tried, Unchecked } from "./bits"
import { FirstSteps, GoesWith, Know } from "./beside"
import { About, Head, Pictures } from "./facts"
import { Read, Refusal } from "./failed"
import { Flow } from "./flow"
import { Include, toNeeds } from "./include"
import { choiceText, sumFor, sumText, unmetOf, wishFor, withUses, type Uses } from "./include-model"
import { install } from "./install"
import { KnownPassword } from "./known"
import { askedOf, askText, firstPlace, roomFor, wishText } from "./model"
import { Opens, SecureAct } from "./opens"
import { serverAppPath } from "./paths"
import { Insides, Places } from "./review"
import { useServerNames } from "./servers"
import { SeatChoice, seatOf } from "./seats"
import { Cannot, useAgentWay, useSetup } from "./setup"
import { agentFirst, isGoing, pressText, setupWords } from "./setup-model"
import { asksNothing, lackOf, type Lack } from "./shop-model"
import { HaveSimilar, SimilarApps } from "./similar"
import { firstStorage, StorageChoiceForm, storageFits, type StorageChoice } from "./storage-choice"

type Offered = ServerAppOffered | ServerAppMoreOffered

const LACKS = {
  memory: "serverapps.offer.titleMissing",
  disk: "serverapps.offer.titleMissing",
  processor: "serverapps.offer.titleProcessor",
  secure: "serverapps.offer.titleSecure",
} as const

/** Why the app cannot be installed on any server now. */
function Lacks({ offer, lack }: { offer: Offered; lack: Lack }) {
  if (lack === "broken") return <Notice title={t("serverapps.offer.broken")}>{t("serverapps.offer.brokenText")}</Notice>
  const need = lack === "disk" && "disk" in offer ? offer.disk : offer.memory
  return (
    <Notice title={t(LACKS[lack])} end={lack === "secure" && <SecureAct />}>
      {t(`serverapps.offer.missingText.${lack}`, { need: bytes(need) })}
    </Notice>
  )
}

/** What the press on the button allows, said beside it. */
const Allows = ({ wishes }: Pick<ServerAppPlan, "wishes">) =>
  wishes.length > 0 && (
    <Notice title={t("serverapps.offer.allows")}>
      <ul className="grid list-disc gap-1 ps-4">
        {wishes.map((w) => (
          <li key={`${w.code}:${w.service}:${w.subject}`} className="[overflow-wrap:anywhere]">
            {wishText(w)}
          </li>
        ))}
      </ul>
    </Notice>
  )

/** An app before it is installed: what it is, what it may reach and takes, and its two ways: with an agent, or alone. */
export function Offer({ offer, detail }: { offer: Offered; detail?: ServerAppDetail }) {
  const form = useId()
  const { several } = useServerNames()
  const extra = "include" in offer ? offer : undefined
  const missing = lackOf(offer, several)
  // With less of it an app may fit after all.
  const lack = missing === "memory" && extra && extra.include.length > 0 ? undefined : missing
  const [uses, setUses] = useState<Uses>({})
  // What the owner chose before a first try that did not work.
  const own = detail && { override: detail.files.override, answers: detail.files.answers }
  const files = { ...offer.files, ...own, ...wishFor(uses) }
  const q = useQuery(`server-offer-check:${offer.checked}:${offer.app}:${lack ?? ""}:${JSON.stringify(uses)}`, () =>
    lack ? Promise.resolve(undefined) : serverAppsCheck({ ...files, app: detail?.id }),
  )
  const [other, setOther] = useState<ServerAppCheck>()
  const [last, setLast] = useState<ServerAppCheck>()
  if (q.data && q.data !== last) setLast(q.data)
  const [secrets, setSecrets] = useState<Record<string, string>>({})
  const [chosen, setMachine] = useState<string>()
  const [onDisk, setDisk] = useState<string>()
  const [stored, setStored] = useState<StorageChoice>()
  const [busy, setBusy] = useState(false)
  const [stepwise, setStepwise] = useState(false)
  const [alone, setAlone] = useState(false)
  const setup = useSetup(lack ? undefined : offer.app)
  const first = detail && detail.include.length > 0 ? detail.include : (extra?.include ?? [])
  const choice = choiceText(first, uses)
  const way = useAgentWay(offer.app, setup.data, setup.reload, choice)
  const going = setup.data !== undefined && isGoing(setup.data)
  useEffect(() => {
    if (!alone) return
    const fields = document.getElementById(form)
    const target = fields?.querySelector("input") ?? document.querySelector<HTMLElement>(`button[form="${form}"]`)
    target?.focus()
  }, [alone, form])
  if (stepwise)
    return (
      <>
        <Head app={offer} chip={<Unchecked />} text={offer.text} />
        <Flow first={{ ...offer.files, ...own }} uses={uses} detail={detail} at="review" />
      </>
    )

  const check = other ?? q.data ?? (q.error ? undefined : last)
  const old = check !== undefined && !other && !q.data
  const include = check && !old ? check.include : withUses(check?.include ?? first, uses)
  const [unmet] = going ? [] : unmetOf(include)
  const use = (id: string, on: boolean) => {
    if (busy) return
    setOther(undefined)
    setUses({ ...uses, [id]: on })
  }
  const plan = check?.plan
  const known = check?.known ?? ("known" in offer ? offer.known : undefined)
  const machine = chosen ?? firstPlace(check?.places ?? [])
  const place = check?.places.find((p) => p.machine === machine)
  const free = place?.room ?? check?.room
  const { rooms, seat } = seatOf(check?.seats, place, onDisk)
  const room = roomFor(plan?.memory ?? 0, free?.memory ?? 0)
  const full = room === "full" || room === "none" || (place !== undefined && hard(place.problems) !== undefined)
  const asked = askedOf(check?.secrets ?? [])
  const storage = stored ?? firstStorage(check?.storage)
  const homeless = !storageFits(check?.storage, storage) || seat === undefined
  // Words of a stranger's file are read step by step, with a tick for all it wants.
  const steps = !offer.checked && check !== undefined && !asksNothing(check)
  const unread = !check && !q.loading && codeOf(q.error) === "notice"
  const failed = !lack && !unread && !steps && ((check && !plan) || (!check && q.error && !q.loading))
  const waits = !lack && (!check || old) && !failed && !unread
  // Without an agent nobody could hear the choice, and too little memory helps neither way.
  const unheard = !going && ((choice !== "" && setup.data?.noWish !== undefined) || (missing === "memory" && full))
  const agent = !lack && !alone && !unheard && (setup.data ? agentFirst(setup.data) : setup.loading)
  const agree = () => {
    setBusy(true)
    void tried(async () => {
      if (await afterNotice(() => serverAppsCheck({ ...files, app: detail?.id }))) q.reload()
    }).then(() => setBusy(false))
  }
  const withoutAgent = () => {
    if (unread) agree()
    else if (steps || (check && !failed && asksNothing(check))) start()
    else setAlone(true)
  }
  const start = () => {
    if (unread) {
      agree()
      return
    }
    if (steps) {
      setStepwise(true)
      return
    }
    if (!check || !plan) return
    setBusy(true)
    void tried(async () => {
      const next = await install({ check, files, detail, secrets, yes: plan.wishes.length > 0, machine, storage, seat })
      if (next) {
        setOther(next)
        setAlone(true)
      } else navigate(serverAppPath(check.app), true)
    }).then(() => setBusy(false))
  }
  return (
    <>
      <Head app={offer} chip={offer.checked ? <Checked /> : <Unchecked />} text={offer.text}>
        {!lack && unmet && (
          <Act size="lg" variant="neutral" onClick={() => toNeeds(unmet)}>
            {t("serverapps.include.choose", { name: unmet.name })}
          </Act>
        )}
        {agent && !unmet && (
          <>
            {way.press}
            {setup.data && !going && (
              <Act size="lg" variant="quiet" loading={busy || old} onClick={withoutAgent}>
                {setupWords.without(setup.data)}
              </Act>
            )}
          </>
        )}
        {!lack &&
          !agent &&
          !unmet &&
          (failed ? (
            <Act
              size="lg"
              variant="neutral"
              onClick={() => {
                setOther(undefined)
                q.reload()
              }}
            >
              {t("serverapps.job.again")}
            </Act>
          ) : (
            <Act
              size="lg"
              variant="neutral"
              type="submit"
              form={form}
              loading={busy || waits}
              disabled={!steps && !unread && (full || homeless || asked.some((s) => !secrets[s.name]))}
            >
              {t("serverapps.review.install")}
            </Act>
          ))}
        {alone && !unmet && !unheard && setup.data?.can && (
          <Act size="lg" variant="quiet" onClick={() => setAlone(false)}>
            {pressText(setup.data)}
          </Act>
        )}
      </Head>
      {extra && <HaveSimilar apps={extra.similar} />}
      {agent && way.below}
      {!agent && setup.data?.cannot === "agent" && <Cannot s={setup.data} />}
      {!agent && waits && (
        <p role="status" className="text-sm text-muted-foreground">
          {t("serverapps.offer.ready")}
        </p>
      )}
      {lack && <Lacks offer={offer} lack={lack} />}
      {!agent && failed && (
        <Notice title={t("serverapps.offer.failed")}>
          <Refusal error={q.error} other={t("serverapps.offer.failedText")} />
        </Notice>
      )}
      {!offer.checked && !lack && (
        <Notice title={t("serverapps.offer.uncheckedTitle")}>{t("serverapps.offer.uncheckedText")}</Notice>
      )}
      {known && !lack && <KnownPassword known={known} />}
      <form
        id={form}
        className="grid min-w-0 gap-8 empty:hidden"
        onSubmit={(e) => {
          e.preventDefault()
          if (!busy && !unmet && !old && (steps || !(full || homeless))) start()
        }}
      >
        {other && <p role="alert">{t("serverapps.review.moved")}</p>}
        {!agent && plan && !steps && <Allows wishes={plan.wishes} />}
        {!agent && !steps && asked.length > 0 && (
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
        {!agent && check && !steps && (
          <StorageChoiceForm storage={check.storage} title={offer.title} value={storage} onValue={setStored} />
        )}
        {!agent && check && !steps && check.places.length > 0 && (
          <Places places={check.places} value={machine} onValue={setMachine} />
        )}
        {!agent && check && !steps && <SeatChoice rooms={rooms} seat={seat} onSeat={setDisk} />}
        {!agent && plan && !steps && full && !place && (
          <Notice title={t("serverapps.offer.titleMissing")}>
            {t("serverapps.offer.missingText.memory", { need: bytes(plan.memory) })}
          </Notice>
        )}
      </form>
      <Pictures title={offer.title} pictures={offer.pictures} />
      <Include
        include={include}
        title={t("serverapps.include.title")}
        sum={sumText(
          extra ? sumFor(extra.memory, extra.include, include, "memory") : (plan?.memory ?? offer.memory),
          extra ? sumFor(extra.download, extra.include, include, "download") : 0,
          free?.memory,
        )}
        onUse={lack || going ? undefined : use}
      />
      <About
        about={offer.about}
        checked={offer.checked}
        beside={
          extra && (
            <>
              <Know know={extra.know} />
              <FirstSteps steps={extra.steps} />
              <GoesWith apps={extra.goesWith} />
              <SimilarApps apps={extra.similar} />
            </>
          )
        }
        needs={{
          memory: offer.memory,
          free: free?.memory,
          ...("disk" in offer && { disk: offer.disk, download: offer.download }),
        }}
      >
        <Group>
          {lack !== "secure" && <Opens secure={offer.secure} />}
          {offer.shared.map((name) => (
            <Row
              key={name}
              label={name === "." ? t("serverapps.offer.folderAll") : t("serverapps.offer.folderIs", { name })}
              hint={t("serverapps.offer.folderHint")}
            />
          ))}
        </Group>
      </About>
      {check && plan && free && (
        <details className="min-w-0">
          <summary className="min-h-8 cursor-pointer py-1 text-sm font-medium max-md:min-h-11">
            {t("serverapps.offer.details")}
          </summary>
          <div className="grid min-w-0 gap-6 pt-4">
            <Insides check={check} plan={plan} files={files} free={rooms.length > 0 ? { ...free, disk: 0 } : free} />
          </div>
        </details>
      )}
      {offer.checked && (
        <Group>
          <OpenRow label={t("packs.offer.pack")} href={packPath(COMMUNITY, offer.app)} />
        </Group>
      )}
      {"file" in offer && offer.file && (
        <p className="text-sm">
          <Out href={offer.file}>{t("serverapps.offer.entry")}</Out>
        </p>
      )}
    </>
  )
}

/** An app whose pack brings more than the app, so it is added on the page of the pack. */
function WholePack({ offer, source }: { offer: ServerAppOffered; source: string }) {
  return (
    <>
      <Head app={offer} chip={offer.checked ? <Checked /> : <Unchecked />} text={offer.text}>
        <Act asChild size="lg" variant="neutral">
          <a href={packPath(source, offer.app)} onClick={followLink}>
            {t("serverapps.offer.whole")}
          </a>
        </Act>
      </Head>
      <HaveSimilar apps={offer.similar} />
      <Notice title={t("serverapps.offer.wholeTitle")}>{t("serverapps.offer.wholeText")}</Notice>
      <Pictures title={offer.title} pictures={offer.pictures} />
      <Include include={offer.include} title={t("serverapps.include.title")} />
      <About
        about={offer.about}
        checked={offer.checked}
        beside={
          <>
            <Know know={offer.know} />
            <FirstSteps steps={offer.steps} />
            <GoesWith apps={offer.goesWith} />
            <SimilarApps apps={offer.similar} />
          </>
        }
        needs={{ memory: offer.memory, disk: offer.disk, download: offer.download }}
      />
    </>
  )
}

const read = (app: string, checked: boolean): Promise<Offered> =>
  checked ? serverShelfGet({ app }) : serverShelfMoreGet({ app })

export function OfferPage({ app, checked, detail }: { app: string; checked: boolean; detail?: ServerAppDetail }) {
  const q = useQuery(`server-offer:${checked}:${app}`, () => read(app, checked))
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
        ) : "source" in offer && offer.source ? (
          <WholePack offer={offer} source={offer.source} />
        ) : (
          <Offer offer={offer} detail={detail} />
        )
      }
    </Read>
  )
}
