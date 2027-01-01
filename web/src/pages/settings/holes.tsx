import { useMemo, useState } from "react"
import { holesGet, holesGive, holesLook, holesPutAway, type HolesReport, type HoleThing } from "../../api/api.gen"
import { t } from "../../i18n"
import { attempt } from "../../lib/act"
import { Loaded } from "../../lib/loaded"
import { navigate } from "../../lib/router"
import { useQuery } from "../../lib/use-query"
import { chatPath } from "../addresses"
import { Headline, Mark } from "../machines/bits"
import { listed, said } from "../machines/model"
import { skillPath } from "../skills-model"
import type { BodyProps } from "./body"
import { Fold } from "./fold"
import { useHead } from "./head"
import {
  factsOf,
  HOLE_ERRORS,
  holePath,
  isOpen,
  isSmall,
  kindName,
  looked,
  stateOf,
  thingKey,
  whyOf,
} from "./holes-model"
import { settingsPath } from "./map"
import { Act, Ask, Group, OpenRow, Quiet, Row, SettingFlip } from "./quiet"
import { saidWhen } from "./said"

const SLOW = 60_000
const FAST = 3_000
const LIST = settingsPath("system/holes")

export function useHoles() {
  const [busy, setBusy] = useState(false)
  const q = useQuery("holes", () => holesGet(), busy ? FAST : SLOW)
  const looking = q.data?.looking ?? false
  if (looking !== busy) setBusy(looking)
  return q
}

const blindText = (r: HolesReport, now: number) =>
  r.checked === 0
    ? t("settings.holes.blind.never")
    : t(`settings.holes.blind.${r.problem ?? "away"}`, { when: saidWhen(r.checked, now) })

/** The state of the check in one line, for the row on the page of the system. */
export function HolesMark({ r }: { r: HolesReport }) {
  const open = r.things.filter(isOpen)
  if (!r.on) return <Mark status="off">{t("settings.holes.off.title")}</Mark>
  if (open.length > 0)
    return <Mark status="error">{t("settings.holes.open.title", { count: open.length, name: open[0]!.name })}</Mark>
  if (r.problem) return <Mark status="warn">{t("settings.holes.blind.title")}</Mark>
  if (r.checked === 0) return <Mark status="off">{t("settings.holes.first.title")}</Mark>
  return <Mark status="ok">{t("settings.holes.none.title")}</Mark>
}

function HolesHead({ r, open, now }: { r: HolesReport; open: readonly HoleThing[]; now: number }) {
  if (!r.on) return <Headline status="off" title={t("settings.holes.off.title")} text={t("settings.holes.off.text")} />
  if (open.length > 0)
    return (
      <>
        <Headline
          status="error"
          title={t("settings.holes.open.title", { count: open.length, name: open[0]!.name })}
          text={t("settings.holes.open.text")}
        />
        {r.problem && <Quiet>{blindText(r, now)}</Quiet>}
      </>
    )
  if (r.looking)
    return <Headline status="busy" title={t("settings.holes.looking")} text={t("settings.holes.lookingText")} />
  if (r.problem) return <Headline status="warn" title={t("settings.holes.blind.title")} text={blindText(r, now)} />
  if (r.checked === 0)
    return <Headline status="off" title={t("settings.holes.first.title")} text={t("settings.holes.first.text")} />
  return <Headline status="ok" title={t("settings.holes.none.title")} text={t("settings.holes.none.text")} />
}

const ThingRow = ({ x }: { x: HoleThing }) => {
  const { status, text } = stateOf(x)
  return (
    <OpenRow
      label={<bdi>{x.name}</bdi>}
      hint={kindName(x.kind)}
      value={text && <Mark status={status}>{text}</Mark>}
      href={holePath(x)}
    />
  )
}

export function Holes({ s, now }: BodyProps) {
  const q = useHoles()
  const look = () =>
    void attempt(() => said(() => holesLook(), HOLE_ERRORS)).then(() => {
      q.reload()
    })
  return (
    <Loaded q={q}>
      {(r) => {
        const open = r.things.filter(isOpen)
        const small = r.things.filter(isSmall)
        return (
          <>
            <HolesHead r={r} open={open} now={now} />
            {open.length > 0 && (
              <Group title={t("settings.holes.list")}>
                {open.map((x) => (
                  <ThingRow key={thingKey(x)} x={x} />
                ))}
              </Group>
            )}
            <Group title={t("settings.holes.how")}>
              <SettingFlip
                s={s}
                k="holes.check"
                label={t("settings.holes.check.label")}
                hint={t("settings.holes.check.hint")}
                saved={q.reload}
              />
              {r.on && (
                <SettingFlip
                  s={s}
                  k="holes.agent"
                  label={t("settings.holes.agent.label")}
                  hint={t("settings.holes.agent.hint")}
                />
              )}
              <Row
                label={t("settings.holes.last")}
                hint={r.checked > 0 ? saidWhen(r.checked, now) : t("settings.system.updates.never")}
              >
                {r.on && (
                  <Act disabled={r.looking} onClick={look}>
                    {t("settings.holes.look")}
                  </Act>
                )}
              </Row>
              {small.length > 0 && (
                <Fold title={t("settings.holes.quiet")}>
                  {small.map((x) => (
                    <ThingRow key={thingKey(x)} x={x} />
                  ))}
                </Fold>
              )}
              {r.things.length > 0 && (
                <Fold title={t("settings.holes.seen")}>
                  {r.things.map((x) => (
                    <Row
                      key={thingKey(x)}
                      label={<bdi>{x.name}</bdi>}
                      hint={[
                        kindName(x.kind),
                        ...(x.notRead.length > 0 ? [t("settings.holes.notRead", { names: listed(x.notRead) })] : []),
                        ...(x.private > 0 ? [t("settings.holes.private", { count: x.private })] : []),
                      ].join(". ")}
                      value={looked(x)}
                    />
                  ))}
                  <Row label={t("settings.holes.unseen")} hint={t("settings.holes.unseenText")} />
                </Fold>
              )}
            </Group>
          </>
        )
      }}
    </Loaded>
  )
}

function OneThing({ x, reload }: { x: HoleThing; reload: () => void }) {
  const [hiding, setHiding] = useState(false)
  const [busy, setBusy] = useState(false)
  const thing = { kind: x.kind, id: x.id }
  const { name } = x
  const open = x.state === "open"
  if (x.holes.length === 0)
    return (
      <Headline
        status={x.state === "unchecked" ? "off" : "ok"}
        title={t("settings.holes.one.none", { name })}
        text={looked(x)}
      />
    )
  const give = () => {
    setBusy(true)
    void attempt(() => said(() => holesGive(thing), HOLE_ERRORS)).then(() => {
      setBusy(false)
      reload()
    })
  }
  return (
    <>
      <Headline
        status={open && !x.away ? "error" : "off"}
        title={t(open ? "settings.holes.one.title" : "settings.holes.one.quiet", {
          name,
          count: open ? x.holes.filter((h) => h.urgent).length || x.holes.length : x.holes.length,
        })}
        text={whyOf(x)}
      >
        {x.chat ? (
          <Act variant="neutral" onClick={() => navigate(chatPath(x.chat!))}>
            {t("settings.holes.chat")}
          </Act>
        ) : x.do === "update" ? (
          <Act variant={open ? "neutral" : undefined} onClick={() => navigate(settingsPath("system"))}>
            {t("settings.holes.toPopcan")}
          </Act>
        ) : (
          x.do && (
            <Act variant="neutral" loading={busy} onClick={give}>
              {t(x.do === "wait" ? "settings.holes.giveWait" : "settings.holes.give")}
            </Act>
          )
        )}
        {x.kind === "skill" && <Act onClick={() => navigate(skillPath(x.id))}>{t("settings.holes.toSkill")}</Act>}
        {open && !x.away && <Act onClick={() => setHiding(true)}>{t("settings.holes.hide")}</Act>}
      </Headline>
      {x.away && <Quiet>{t("settings.holes.hidden")}</Quiet>}
      {x.chat ? (
        <Quiet>{t("settings.holes.agentHas")}</Quiet>
      ) : (
        x.do && <Quiet>{t(`settings.holes.advice.${x.do}`)}</Quiet>
      )}
      <Fold title={t("settings.holes.facts")}>
        {x.holes.map((h) => (
          <Row
            key={`${h.id}:${h.package}:${h.version}`}
            label={
              <>
                <bdi>{h.package}</bdi>{" "}
                <a href={h.link} target="_blank" rel="noreferrer" className="underline underline-offset-2">
                  {h.id}
                </a>
              </>
            }
            hint={
              <>
                <span className="block">{factsOf(h)}</span>
                {h.title && <span dir="auto">{t("settings.holes.fact.said", { text: h.title })}</span>}
              </>
            }
          />
        ))}
      </Fold>
      <Ask
        open={hiding}
        onClose={() => setHiding(false)}
        tone="primary"
        title={t("settings.holes.hideTitle")}
        description={t("settings.holes.hideText", { name })}
        confirm={t("settings.holes.hideDo")}
        onConfirm={() => {
          setHiding(false)
          void attempt(() => said(() => holesPutAway(thing), HOLE_ERRORS)).then((ok) => {
            if (ok) navigate(LIST)
            else reload()
          })
        }}
      />
    </>
  )
}

export function OneHole({ item = "" }: BodyProps) {
  const q = useHoles()
  const x = q.data?.things.find((a) => thingKey(a) === item)
  const name = x?.name
  useHead(
    useMemo(
      () => ({
        title: name ?? t("settings.map.hole.label"),
        parent: { label: t("settings.map.holes.label"), onBack: () => navigate(LIST) },
      }),
      [name],
    ),
  )
  return (
    <Loaded q={q}>
      {() =>
        x ? (
          <OneThing x={x} reload={q.reload} />
        ) : (
          <Headline title={t("settings.holes.one.gone")} text={t("settings.holes.one.goneText")}>
            <Act onClick={() => navigate(LIST)}>{t("settings.holes.one.back")}</Act>
          </Headline>
        )
      }
    </Loaded>
  )
}
