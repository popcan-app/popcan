import { useState, type ReactNode } from "react"
import {
  machinesCodeCreate,
  machinesCodeDrop,
  machinesCodeGet,
  machinesRemove,
  type MachineNewCode,
  type MachineServer,
} from "../../api/api.gen"
import { codeOf } from "../../api/problem"
import { t } from "../../i18n"
import { attempt } from "../../lib/act"
import { bytes } from "../../lib/format"
import { navigate } from "../../lib/router"
import { useNow } from "../../lib/use-now"
import { useQuery } from "../../lib/use-query"
import { machinesGet } from "../../api/api.gen"
import { PageHead, Step, Steps } from "../address/bits"
import { Command } from "../backups/bits"
import { Act, Dlg, Group, OpenRow, Quiet, Row } from "../settings/quiet"
import { isGone, Mark } from "./bits"
import { hard, minutesLeft, PREPARE, problemText, said } from "./model"
import { NameField, nameFits, rename } from "./name"
import { SERVERS } from "./paths"

type Kind = "own" | "rented"

const WAIT_MS = 3_000
const TICK_MS = 5_000
const HELP = ["notFound", "system", "busy", "phone", "code", "stranger", "tunnel", "nothing", "other"] as const
const KNOW = ["stash", "only", "off"] as const
const STICK = ["download", "write", "start", "setup", "out"] as const

const step = (n: number) => t("machines.add.step", { step: n })
const Actions = ({ children }: { children: ReactNode }) => (
  <div className="flex min-w-0 flex-wrap items-center gap-2">{children}</div>
)

function Kinds({ onPick }: { onPick: (kind: Kind) => void }) {
  return (
    <>
      <PageHead title={t("machines.add.title")} text={t("machines.add.text")} step={step(1)} />
      <Group title={t("machines.add.kinds")}>
        <OpenRow label={t("machines.add.own.label")} hint={t("machines.add.own.about")} onOpen={() => onPick("own")} />
        <OpenRow
          label={t("machines.add.rented.label")}
          hint={t("machines.add.rented.about")}
          onOpen={() => onPick("rented")}
        />
      </Group>
      <Group title={t("machines.add.know.title")}>
        {KNOW.map((id) => (
          <Row key={id} label={<span className="font-normal">{t(`machines.add.know.${id}`)}</span>} />
        ))}
      </Group>
    </>
  )
}

function Needs({ kind, busy, onNext, onBack }: { kind: Kind; busy: boolean; onNext: () => void; onBack: () => void }) {
  return (
    <>
      <PageHead title={t(`machines.add.${kind}.label`)} text={t(`machines.add.${kind}.text`)} step={step(2)} />
      <Group title={t(`machines.add.${kind}.must`)}>
        {kind === "own" ? (
          <>
            <Row label={t("machines.add.own.on")} hint={t("machines.add.own.onText")} />
            <Row label={t("machines.add.own.memory")} hint={t("machines.add.own.memoryText")} />
            <Row label={t("machines.add.own.disk")} hint={t("machines.add.own.diskText")} />
            <Row label={t("machines.add.own.age")} hint={t("machines.add.own.ageText")} />
          </>
        ) : (
          <>
            <Row label={t("machines.add.rented.system")} hint={t("machines.add.rented.systemText")} />
            <Row label={t("machines.add.rented.memory")} />
            <Row label={t("machines.add.rented.disk")} />
            <Row label={t("machines.add.rented.place")} hint={t("machines.add.rented.placeText")} />
          </>
        )}
      </Group>
      {kind === "rented" && <Quiet>{t("machines.add.rented.note")}</Quiet>}
      <Actions>
        <Act variant="neutral" loading={busy} onClick={onNext}>
          {t(kind === "own" ? "machines.add.next" : "machines.add.have")}
        </Act>
        <Act onClick={onBack}>{t("common.action.back")}</Act>
      </Actions>
    </>
  )
}

function Stick({ onClose }: { onClose: () => void }) {
  return (
    <Dlg
      onClose={onClose}
      title={t("machines.add.stick.title")}
      footer={
        <Act variant="neutral" onClick={onClose}>
          {t("machines.add.stick.ok")}
        </Act>
      }
    >
      <ol className="grid list-decimal gap-3 ps-5 text-sm">
        {STICK.map((id) => (
          <li key={id}>{t(`machines.add.stick.${id}`)}</li>
        ))}
      </ol>
    </Dlg>
  )
}

function Join({
  kind,
  code,
  onHelp,
  onStop,
}: {
  kind: Kind
  code: MachineNewCode
  onHelp: () => void
  onStop: () => void
}) {
  const now = useNow(TICK_MS)
  const [stick, setStick] = useState(false)
  const label = t("machines.add.go.command")
  return (
    <>
      <PageHead title={t(`machines.add.go.${kind}`)} step={step(3)} />
      <Steps>
        <Step n={1} title={t("machines.add.go.first")}>
          <p className="text-base">{t(kind === "own" ? "machines.add.go.install" : "machines.add.go.console")}</p>
          {kind === "own" && (
            <Act className="justify-self-start" onClick={() => setStick(true)}>
              {t("machines.add.go.how")}
            </Act>
          )}
        </Step>
        <Step n={2} title={t("machines.add.go.prepare")}>
          <p className="text-base">{t("machines.add.go.prepareText")}</p>
          <Command text={PREPARE} label={label} />
        </Step>
        <Step n={3} title={t("machines.add.go.join")}>
          <p className="text-base">{t("machines.add.go.joinText")}</p>
          <Command text={code.command} label={label} />
          <p className="text-sm text-muted-foreground tabular-nums">
            {t("machines.add.go.left", { count: minutesLeft(code.expiresAt, now) })}
          </p>
        </Step>
        <Step n={4} title={t("machines.add.go.wait")}>
          <p className="text-base">{t("machines.add.go.waitText")}</p>
        </Step>
      </Steps>
      <Actions>
        <span role="status" className="me-2 text-sm">
          <Mark status="busy">{t("machines.add.go.waiting")}</Mark>
        </span>
        <Act onClick={onHelp}>{t("machines.add.go.message")}</Act>
        <Act onClick={onStop}>{t("common.action.stop")}</Act>
      </Actions>
      {stick && <Stick onClose={() => setStick(false)} />}
    </>
  )
}

function Help({ busy, onNew, onBack }: { busy: boolean; onNew: () => void; onBack: () => void }) {
  return (
    <>
      <PageHead title={t("machines.help.title")} text={t("machines.help.text")} />
      <div className="grid min-w-0 divide-y divide-border border-y border-border">
        {HELP.map((id) => (
          <Row key={id} label={t(`machines.help.${id}.label`)} hint={t(`machines.help.${id}.text`)} />
        ))}
      </div>
      <Actions>
        <Act variant="neutral" onClick={onBack}>
          {t("machines.help.back")}
        </Act>
        <Act loading={busy} onClick={onNew}>
          {t("machines.add.again")}
        </Act>
      </Actions>
    </>
  )
}

function Joined({ server, onOut }: { server: MachineServer; onOut: () => void }) {
  const detail = useQuery(`machine:${server.id}`, () => machinesGet({ machine: server.id }), WAIT_MS).data
  const [name, setName] = useState(server.name)
  const [busy, setBusy] = useState<"name" | "out">()
  const { room } = detail ?? server
  const no = detail && hard(detail.problems)
  const text = [
    room.memory > 0 && t("machines.add.joined.room", { memory: bytes(room.memory), disk: bytes(room.diskFree) }),
    detail && (no ? t("machines.add.joined.small", { why: problemText(no) }) : t("machines.add.joined.fits")),
  ]
  const done = async () => {
    setBusy("name")
    const ok = name.trim() === server.name || (await rename(server.id, name))
    setBusy(undefined)
    if (ok) navigate(SERVERS)
  }
  const out = async () => {
    setBusy("out")
    await attempt(async () => {
      await said(() => machinesRemove({ machine: server.id, lost: true }))
      onOut()
    })
    setBusy(undefined)
  }
  return (
    <>
      <PageHead title={t("machines.add.joined.title")} text={text.filter(Boolean).join(" ") || undefined} />
      <form
        className="grid max-w-md min-w-0 gap-5"
        onSubmit={(e) => {
          e.preventDefault()
          if (nameFits(name)) void done()
        }}
      >
        <NameField label={t("machines.add.joined.name")} value={name} onChange={setName} />
        <Actions>
          <Act type="submit" variant="neutral" loading={busy === "name"} disabled={!nameFits(name) || busy === "out"}>
            {t("common.action.done")}
          </Act>
          <Act variant="danger-ghost" loading={busy === "out"} disabled={busy === "name"} onClick={() => void out()}>
            {t("machines.add.joined.notYours")}
          </Act>
        </Actions>
      </form>
      {server.from && <Quiet>{t("machines.add.joined.from", { address: server.from })}</Quiet>}
    </>
  )
}

function Ended({ kind, busy, onNew }: { kind: "expired" | "used" | "out"; busy: boolean; onNew: () => void }) {
  return (
    <>
      <PageHead title={t(`machines.add.${kind}.title`)} text={t(`machines.add.${kind}.text`)} />
      <Actions>
        <Act variant="neutral" loading={busy} onClick={onNew}>
          {t("machines.add.again")}
        </Act>
        <Act onClick={() => navigate(SERVERS)}>{t("machines.add.later")}</Act>
      </Actions>
    </>
  )
}

/** False when a server has joined with the code in the meantime, which the page must show then. */
async function dropped(code: string): Promise<boolean> {
  try {
    await machinesCodeDrop({ code })
    return true
  } catch (e) {
    if (!isGone(e)) throw e
  }
  try {
    return (await machinesCodeGet({ code })).state !== "used"
  } catch (e) {
    if (!isGone(e)) throw e
    return true
  }
}

/** The code is shown once, so it lives only as long as this page. */
export function AddServer() {
  const [kind, setKind] = useState<Kind>()
  const [code, setCode] = useState<MachineNewCode>()
  const [help, setHelp] = useState(false)
  const [busy, setBusy] = useState(false)
  const [out, setOut] = useState(false)
  const [unreachable, setUnreachable] = useState(false)
  const [settled, setSettled] = useState(false)
  const id = code?.id
  const { data: state, error: unread } = useQuery(
    `machine-code:${id ?? ""}:${settled}`,
    () => (id === undefined ? Promise.resolve(undefined) : machinesCodeGet({ code: id })),
    id === undefined || settled ? 0 : WAIT_MS,
  )
  const [last, setLast] = useState(state)
  if (state && state !== last) setLast(state)
  const seen = last?.id === id ? last : undefined
  const over = seen !== undefined && seen.state !== "open"
  if (over && !settled) setSettled(true)

  const create = () => {
    setBusy(true)
    void attempt(async () => {
      try {
        if (id !== undefined && !over && !(await dropped(id))) return
        setCode(await machinesCodeCreate())
        setSettled(false)
        setHelp(false)
        setOut(false)
      } catch (e) {
        if (codeOf(e) !== "address") await said(() => Promise.reject(e))
        setUnreachable(true)
      }
    }).then(() => setBusy(false))
  }
  const stop = () =>
    void attempt(async () => {
      if (id !== undefined && !(await dropped(id))) return
      setCode(undefined)
      setKind(undefined)
    })

  if (unreachable)
    return (
      <>
        <PageHead title={t("machines.add.address.title")} text={t("machines.add.address.text")} />
        <Actions>
          <Act variant="neutral" onClick={() => navigate("/settings/address")}>
            {t("machines.add.address.action")}
          </Act>
          <Act onClick={() => setUnreachable(false)}>{t("common.action.back")}</Act>
        </Actions>
      </>
    )
  if (out) return <Ended kind="out" busy={busy} onNew={create} />
  if (!kind) return <Kinds onPick={setKind} />
  if (!code) return <Needs kind={kind} busy={busy} onNext={create} onBack={() => setKind(undefined)} />
  if (seen?.state === "used")
    return seen.machine ? (
      <Joined server={seen.machine} onOut={() => setOut(true)} />
    ) : (
      <Ended kind="used" busy={busy} onNew={create} />
    )
  if (seen?.state === "expired" || (!over && isGone(unread))) return <Ended kind="expired" busy={busy} onNew={create} />
  if (help) return <Help busy={busy} onNew={create} onBack={() => setHelp(false)} />
  return <Join kind={kind} code={code} onHelp={() => setHelp(true)} onStop={stop} />
}
