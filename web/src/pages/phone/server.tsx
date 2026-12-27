import { Callout, LoadError, RadioGroup, RadioGroupItem, Skeleton } from "@popcan/ui"
import { useState } from "react"
import {
  phoneDelete,
  phoneLogins,
  phoneLoginsPut,
  phonePlace,
  phonePlacePut,
  type MachinePhoneLogins,
  type MachinePhonePlace,
} from "../../api/api.gen"
import { t } from "../../i18n"
import { kitProps } from "../../i18n/kit.gen"
import { attempt } from "../../lib/act"
import { navigate } from "../../lib/router"
import { useSettings } from "../../lib/settings"
import { useNow } from "../../lib/use-now"
import { useQuery } from "../../lib/use-query"
import { Page } from "../apps/parts"
import { Headline } from "../machines/bits"
import { hard, machinesOn, placeName, problemText, said } from "../machines/model"
import { phoneMoves } from "../machines/move-model"
import { serverPath } from "../machines/paths"
import { Act, Ask, Group, NoRows, Quiet, Row } from "../settings/quiet"
import { saidWhen } from "../settings/said"
import { phonePath } from "../phone-view"
import { MoveNotice, PhoneWayBack, usePhoneMove, MoveWork, Older, waitsForOlder } from "./move"
import { OtherPhones } from "./others"
import { PhoneHead } from "./parts"

const LOOK_MS = 15_000

export const usePhoneLogins = (on: boolean) =>
  useQuery(`phone-logins:${on}`, () => (on ? phoneLogins() : Promise.resolve(undefined)), on ? LOOK_MS : 0)

/** Said on the page of the phone while no login goes there. */
export function LoginsStopped() {
  const logins = usePhoneLogins(machinesOn(useSettings())).data
  if (!logins?.stoppedAt) return null
  return (
    <Callout
      tone="danger"
      role="status"
      title={t("machines.phone.logins.stopped.title")}
      actions={<Act onClick={() => navigate(phonePath("server"))}>{t("machines.phone.logins.stopped.look")}</Act>}
    />
  )
}

function loginText({ askedAt, sentAt, filledAt }: MachinePhoneLogins["asked"][number], now: number): string {
  if (sentAt && filledAt && filledAt >= sentAt)
    return t("machines.phone.logins.filled", { when: saidWhen(filledAt, now) })
  if (sentAt) return t("machines.phone.logins.sent", { when: saidWhen(sentAt, now) })
  return t("machines.phone.logins.notSent", { when: saidWhen(askedAt, now) })
}

function Logins({
  logins,
  name,
  now,
  reload,
}: {
  logins: MachinePhoneLogins
  name: string
  now: number
  reload: () => void
}) {
  const [busy, setBusy] = useState(false)
  const { stoppedAt, asked } = logins
  const put = (on: boolean) => {
    setBusy(true)
    void attempt(async () => {
      await said(() => phoneLoginsPut({ on }))
      reload()
    }).then(() => setBusy(false))
  }
  return (
    <>
      {stoppedAt ? (
        <Headline
          status="error"
          title={t("machines.phone.logins.stopped.title")}
          text={t("machines.phone.logins.stopped.text", { name, when: saidWhen(stoppedAt, now) })}
        >
          <Act variant="neutral" loading={busy} onClick={() => put(true)}>
            {t("machines.phone.logins.stopped.go")}
          </Act>
          <Act onClick={() => navigate("/stash")}>{t("machines.phone.logins.stopped.stash")}</Act>
        </Headline>
      ) : null}
      <Group title={t("machines.phone.logins.title")} description={t("machines.phone.logins.text")}>
        {asked.map((a) => (
          <Row key={`${a.entry}:${a.target}:${a.askedAt}`} label={<bdi>{a.title}</bdi>} hint={loginText(a, now)} />
        ))}
        {asked.length === 0 && <NoRows>{t("machines.phone.logins.none")}</NoRows>}
      </Group>
      {stoppedAt ? (
        <Quiet>{t("machines.phone.logins.stopped.if")}</Quiet>
      ) : (
        <Act className="justify-self-start" loading={busy} onClick={() => put(false)}>
          {t("machines.phone.logins.stop")}
        </Act>
      )}
    </>
  )
}

/** Where a phone that is not made yet will run. */
function Choose({ place, reload }: { place: MachinePhonePlace; reload: () => void }) {
  const [value, setValue] = useState(place.machine)
  const [busy, setBusy] = useState(false)
  const chosen = place.places.find((p) => p.machine === value)
  const save = () => {
    setBusy(true)
    void attempt(async () => {
      await said(() => phonePlacePut({ machine: value }))
      reload()
    }).then(() => setBusy(false))
  }
  return (
    <>
      <Headline title={t("machines.phone.place.choose")} text={t("machines.phone.place.chooseText")} />
      <RadioGroup variant="card" aria-label={t("machines.phone.place.label")} value={value} onValueChange={setValue}>
        {place.places.map((p) => (
          <RadioGroupItem
            key={p.machine}
            value={p.machine}
            disabled={hard(p.problems) !== undefined}
            description={
              p.problems.length > 0
                ? p.problems.map(problemText).join(". ")
                : t(p.main ? "machines.phone.place.here" : "machines.phone.place.fits")
            }
            label={<bdi>{p.name}</bdi>}
          />
        ))}
      </RadioGroup>
      {chosen && !chosen.main && (
        <Callout tone="neutral" title={t("machines.phone.place.logins")}>
          {t("machines.phone.place.loginsText")}
        </Callout>
      )}
      {value === place.machine ? (
        <p role="status" className="text-sm text-muted-foreground">
          {t("machines.phone.place.saved", { name: placeName(place) ?? "" })}
        </p>
      ) : (
        <Act variant="neutral" className="justify-self-start" loading={busy} onClick={save}>
          {t("common.action.save")}
        </Act>
      )}
    </>
  )
}

function Remove({ name, away, reload }: { name: string; away: boolean; reload: () => void }) {
  const [asked, setAsked] = useState(false)
  const [busy, setBusy] = useState(false)
  const remove = () => {
    setBusy(true)
    void attempt(async () => {
      await said(() => phoneDelete())
      reload()
    }).then(() => setBusy(false))
  }
  return (
    <Group>
      <Row
        label={t("machines.phone.delete.label")}
        hint={t(away ? "machines.phone.delete.away" : "machines.phone.delete.hint")}
      >
        <Act variant="danger-ghost" loading={busy} disabled={away} onClick={() => setAsked(true)}>
          {t("common.action.delete")}
        </Act>
      </Row>
      <Ask
        open={asked}
        onClose={() => setAsked(false)}
        title={t("machines.phone.delete.title", { name })}
        description={t("machines.phone.delete.text")}
        confirm={t("machines.phone.delete.label")}
        tone="danger"
        onConfirm={remove}
      />
    </Group>
  )
}

export function ServerPage() {
  const now = useNow(60_000)
  const settings = useSettings()
  const on = machinesOn(settings)
  const place = useQuery(`phone-place:${on}`, () => (on ? phonePlace() : Promise.resolve(undefined)), on ? LOOK_MS : 0)
  const logins = usePhoneLogins(on)
  const move = usePhoneMove(on)
  const { data } = place
  const { job, back } = move.data ?? {}
  const nameOf = (machine: string) => data?.places.find((p) => p.machine === machine)?.name ?? t("machines.unnamed")
  const reload = () => {
    place.reload()
    move.reload()
  }
  const name = data ? (placeName(data) ?? "") : ""
  const at = data?.places.find((p) => p.machine === data.machine)
  const main = at?.main === true
  return (
    <>
      <PhoneHead title={t("machines.phone.place.title")} />
      <Page>
        {settings.ready && !on ? (
          <Quiet>{t("machines.error.off")}</Quiet>
        ) : !data ? (
          place.error ? (
            <LoadError {...kitProps.loadError} onRetry={place.reload} />
          ) : (
            <Skeleton className="h-40 w-full rounded-xl" />
          )
        ) : phoneMoves(job) ? (
          <MoveWork job={job} nameOf={nameOf} reload={reload} />
        ) : data.made ? (
          <>
            <Headline
              title={t("machines.phone.place.on", { name })}
              text={t(main ? "machines.phone.place.onHere" : "machines.phone.place.onText")}
            >
              {data.places.length > 1 && (
                <Act variant="neutral" onClick={() => navigate(phonePath("move"))}>
                  {t("machines.phone.move.go")}
                </Act>
              )}
              <Act onClick={() => navigate(serverPath(data.machine))}>{t("machines.phone.away.look")}</Act>
            </Headline>
            <MoveNotice job={job} name={name} now={now} />
            {back && <PhoneWayBack back={back} name={nameOf(back.machine)} now={now} reload={reload} />}
            <Remove name={name} away={at?.problems.some((p) => p.code === "away") === true} reload={place.reload} />
          </>
        ) : (
          <>
            {back && (
              <PhoneWayBack back={{ ...back, loses: true }} name={nameOf(back.machine)} now={now} reload={reload} />
            )}
            <Choose key={data.machine} place={data} reload={place.reload} />
          </>
        )}
        {move.data && waitsForOlder(move.data) && <Older state={move.data} reload={reload} />}
        {data && !phoneMoves(job) && <OtherPhones others={move.data?.others ?? []} nameOf={nameOf} reload={reload} />}
        {logins.data?.machine ? <Logins logins={logins.data} name={name} now={now} reload={logins.reload} /> : null}
      </Page>
    </>
  )
}
