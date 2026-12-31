import { cn, LoadError, TextButton } from "@popcan/ui"
import { useEffect, useRef, useState, type ReactNode } from "react"
import {
  callsNotice,
  callsOverview,
  modelRoles,
  numbersOverview,
  numbersUsage,
  type CallsOverview,
  type NumbersOverview,
  type NumbersUsage,
  type SipTrunk,
} from "../../api/api.gen"
import { t, type MessageKey } from "../../i18n"
import { kitProps } from "../../i18n/kit.gen"
import { navigate, useLocation } from "../../lib/router"
import { useNarrow } from "../../lib/use-narrow"
import { useQuery } from "../../lib/use-query"
import { PageShell } from "../../shell/page-shell"
import { voiceLines } from "../calls/calls-model"
import { linePath, NUMBERS_PATH } from "../calls/paths"
import { callsTabs } from "../calls/tabs"
import { AccountDialog, AccountList, DisconnectDialog } from "./accounts"
import { OpenRow, Quiet, Rows, Section, touch, useSettings, Wrong } from "./bits"
import { BoxCertificateDialog, BoxDialog, EditBoxDialog } from "./box"
import { BoxAccountDialog } from "./box-account"
import { isBox } from "./box-model"
import { CallingSection, callingSays, SoundDialog } from "./calling"
import { ConnectDialog, EditServiceDialog, FirstCalls, ServiceChoices } from "./connect"
import { LineDialog, LineList, ReleaseDialog } from "./lines"
import { ConsentDialog, ListeningSection, listeningSays } from "./listening"
import { isProviderAccount, listeningOf, sendingNow, type Provider } from "./numbers-model"
import { NoticeDialog, PhraseDialog, RecordingSection, recordingSays } from "./recording"
import { CertificateDialog, SipDialog } from "./sip"
import { LimitsDialog, nextMonthText, SpendingSection } from "./spending"

type Open =
  | { at: "connect"; provider?: Provider }
  | { at: "account" | "edit" | "disconnect" | "extension" | "certificate" | "release"; id: string }
  | { at: "sip"; line?: string }
  | { at: "box"; id?: string; number?: string; line?: string; first: boolean }
  | { at: "firstCalls"; number: string }
  | { at: "notice"; scope: "waits" | "off" }
  | { at: "limits" | "sound" | "consent" | "phrase" }

const parts = {
  listening: "numbers.listening.title",
  recording: "numbers.recording.title",
  calling: "numbers.calling.title",
} as const satisfies Record<string, MessageKey>
type Part = keyof typeof parts

const isPart = (v: string | null): v is Part => v !== null && Object.hasOwn(parts, v)

const goPart = (part: Part) => navigate(`${NUMBERS_PATH}?part=${part}`)

const home = () => navigate(NUMBERS_PATH, true)

const REGISTERING_MS = 2000

function Note({ action, onAction, children }: { action: string; onAction: () => void; children: ReactNode }) {
  return (
    <div className="flex min-w-0 flex-wrap items-center gap-x-3 gap-y-1">
      <Wrong tone="warn">{children}</Wrong>
      <TextButton className="max-md:min-h-11" onClick={onAction}>
        {action}
      </TextButton>
    </div>
  )
}

function Page({
  overview,
  calls,
  usage,
  reload,
}: {
  overview: NumbersOverview
  calls: CallsOverview
  usage: NumbersUsage | undefined
  reload: () => void
}) {
  const settings = useSettings()
  const notice = useQuery("calls:notice", () => callsNotice())
  const roles = useQuery("numbers:roles", () => modelRoles())
  const [open, setOpen] = useState<Open>()
  const narrow = useNarrow()
  const query = new URLSearchParams(useLocation().split("?")[1])
  const asked = query.get("part")
  const part = isPart(asked) ? asked : undefined
  const place = narrow ? part : undefined
  const line = open ? undefined : overview.lines.find((l) => l.id === query.get("line"))
  const body = useRef<HTMLDivElement>(null)
  const close = () => setOpen(undefined)
  const show = (what: string) =>
    body.current?.querySelector(`[data-part=${what}]`)?.scrollIntoView({ block: "start", behavior: "smooth" })
  useEffect(() => {
    if (part && !narrow) body.current?.querySelector(`[data-part=${part}]`)?.scrollIntoView({ block: "start" })
  }, [part, narrow])

  const changed = () => {
    reload()
    settings.reload()
    notice.reload()
    roles.reload()
  }
  const role = roles.data?.find((r) => r.role === "stt")
  const mode = settings.value("calls.transcribe")
  const listening = listeningOf(mode, role)
  const paused = overview.paused || usage?.paused === true
  const sending = sendingNow(paused, usage)
  const voice = voiceLines(calls.routes)
  const free = overview.lines.filter((l) => l.provider !== "sip" && l.provider !== "fritzbox" && !voice.includes(l.id))
  const services = overview.accounts.filter((a) => a.provider !== "sip")
  const target = open && "id" in open ? open.id : undefined
  const account = overview.accounts.find((a) => a.id === target)
  const trunk = calls.trunks.find((x) => x.id === target)
  const releasing = overview.lines.find((l) => l.id === target)
  const sipDone = (made: SipTrunk) => {
    const first = voice.length === 0 && (open?.at === "sip" || open?.at === "extension")
    const number = overview.lines.find((l) => l.id === made.line)?.number
    reload()
    setOpen(first ? { at: "firstCalls", number: number ?? made.username } : undefined)
  }

  const connectBox = overview.homeBoxes ? () => setOpen({ at: "box", first: voice.length === 0 }) : undefined

  return (
    <>
      <div
        ref={body}
        key={place ?? "all"}
        className={cn(
          "mx-auto grid w-full max-w-180 min-w-0 content-start gap-12 px-6 pt-12 pb-20 max-md:gap-10 max-md:px-4 max-md:pt-7",
          touch,
          place && "max-md:pt-6",
        )}
      >
        {overview.accounts.length === 0 && overview.lines.length === 0 ? (
          <section
            aria-labelledby="no-numbers"
            className="mx-auto grid w-full max-w-128 min-w-0 gap-8 pt-6 max-md:pt-2"
          >
            <div className="grid min-w-0 gap-3">
              <h2 id="no-numbers" className="text-3xl leading-tight font-medium tracking-tight text-balance">
                {t("numbers.empty.title")}
              </h2>
              <p className="max-w-[52ch] text-base leading-relaxed text-pretty text-muted-foreground">
                {t("numbers.empty.lead")}
              </p>
            </div>
            <ServiceChoices
              onService={(provider) => setOpen({ at: "connect", provider })}
              onBox={connectBox}
              onSip={() => setOpen({ at: "sip" })}
            />
            <Quiet>{t("numbers.connect.tryFirst")}</Quiet>
          </section>
        ) : (
          <>
            {!place && (
              <>
                <LineList
                  overview={overview}
                  calls={calls}
                  paused={paused}
                  notes={
                    sending !== "on" || listening.trouble ? (
                      <div className="grid gap-2">
                        {sending === "limit" && usage && (
                          <Note action={t("numbers.month.raise")} onAction={() => setOpen({ at: "limits" })}>
                            {t("numbers.month.note.limit", { date: nextMonthText(usage.since) })}
                          </Note>
                        )}
                        {sending === "price" && (
                          <Note action={t("numbers.month.note.why")} onAction={() => show("month")}>
                            {t("numbers.month.note.price")}
                          </Note>
                        )}
                        {listening.trouble && (
                          <Note
                            action={t("numbers.listening.title")}
                            onAction={() => (narrow ? goPart : show)("listening")}
                          >
                            {listening.who === "key"
                              ? t("numbers.listening.says.stopped")
                              : t("numbers.listening.note")}
                          </Note>
                        )}
                      </div>
                    ) : undefined
                  }
                  onOpen={(id) => navigate(linePath(id))}
                  onAdd={() => setOpen({ at: "connect" })}
                />
                {overview.accounts.length > 0 && (
                  <Section title={t("numbers.accounts.title")} lead={t("numbers.accounts.lead")}>
                    <AccountList overview={overview} calls={calls} onOpen={(id) => setOpen({ at: "account", id })} />
                  </Section>
                )}
                {services.length > 0 && usage && (
                  <SpendingSection
                    usage={usage}
                    accounts={overview.accounts}
                    paused={paused}
                    onLimits={() => setOpen({ at: "limits" })}
                  />
                )}
              </>
            )}
            {narrow && !place && (
              <Section title={t("numbers.how.title")}>
                <Rows>
                  <OpenRow
                    label={t(parts.listening)}
                    description={listeningSays(listening)}
                    onClick={() => goPart("listening")}
                  />
                  <OpenRow
                    label={t(parts.recording)}
                    description={recordingSays(settings.value("calls.record"), notice.data?.scope)}
                    onClick={() => goPart("recording")}
                  />
                  <OpenRow
                    label={t(parts.calling)}
                    description={callingSays(settings, calls.sound)}
                    onClick={() => goPart("calling")}
                  />
                </Rows>
              </Section>
            )}
            {(!narrow || place === "listening") && (
              <ListeningSection
                settings={settings}
                role={role}
                hideTitle={place !== undefined}
                onAsk={() => setOpen({ at: "consent" })}
                onChanged={changed}
              />
            )}
            {(!narrow || place === "recording") && (
              <RecordingSection
                settings={settings}
                notice={notice.data}
                hideTitle={place !== undefined}
                onNotice={notice.reload}
                onTurnOff={(scope) => setOpen({ at: "notice", scope })}
                onPhrase={() => setOpen({ at: "phrase" })}
              />
            )}
            {(!narrow || place === "calling") && (
              <CallingSection
                settings={settings}
                overview={overview}
                calls={calls}
                hideTitle={place !== undefined}
                onChanged={reload}
                onSound={() => setOpen({ at: "sound" })}
              />
            )}
          </>
        )}
      </div>

      {line && (
        <LineDialog
          key={line.id}
          line={line}
          overview={overview}
          calls={calls}
          usage={usage}
          paused={paused}
          onClose={home}
          onChanged={reload}
          onRelease={() => {
            setOpen({ at: "release", id: line.id })
            home()
          }}
          onAddCalls={() => {
            setOpen(
              line.provider === "fritzbox"
                ? { at: "box", id: line.account, line: line.id, first: voice.length === 0 }
                : { at: "sip", line: line.id },
            )
            home()
          }}
          onBox={() => {
            setOpen({ at: "account", id: line.account })
            home()
          }}
        />
      )}
      {open?.at === "release" && releasing && (
        <ReleaseDialog
          line={releasing}
          account={overview.accounts.find((a) => a.id === releasing.account)}
          onClose={close}
          onDone={reload}
        />
      )}
      {open?.at === "connect" && (
        <ConnectDialog
          provider={open.provider}
          accounts={overview.accounts}
          lines={overview.lines}
          hookOrigin={overview.hookOrigin}
          onBox={connectBox}
          onSip={() => setOpen({ at: "sip" })}
          onCalls={(id) => setOpen({ at: "sip", line: id })}
          onChanged={reload}
          onClose={close}
        />
      )}
      {open?.at === "box" && (
        <BoxDialog
          id={open.id}
          number={open.number}
          line={open.line}
          onBack={open.id ? undefined : () => setOpen({ at: "connect" })}
          onChanged={reload}
          onReview={(id) => setOpen({ at: "certificate", id })}
          onClose={close}
          onDone={(number) => setOpen(open.first ? { at: "firstCalls", number } : undefined)}
        />
      )}
      {open?.at === "account" && account && isBox(account) && (
        <BoxAccountDialog
          account={account}
          onClose={close}
          onChanged={reload}
          onEdit={() => setOpen({ at: "edit", id: account.id })}
          onPhone={(number) => setOpen({ at: "box", id: account.id, number, first: voice.length === 0 })}
          onCertificate={() => setOpen({ at: "certificate", id: account.id })}
          onRemove={() => setOpen({ at: "disconnect", id: account.id })}
        />
      )}
      {open?.at === "edit" && account && isBox(account) && (
        <EditBoxDialog
          id={account.id}
          onClose={close}
          onChanged={reload}
          onReview={() => setOpen({ at: "certificate", id: account.id })}
        />
      )}
      {open?.at === "certificate" && account && isBox(account) && (
        <BoxCertificateDialog id={account.id} onClose={close} onChanged={reload} />
      )}
      {open?.at === "account" && account && !isBox(account) && (
        <AccountDialog
          account={account}
          overview={overview}
          calls={calls}
          usage={usage}
          onClose={close}
          onChanged={reload}
          onEdit={() => setOpen({ at: "edit", id: account.id })}
          onExtension={() => setOpen({ at: "extension", id: account.id })}
          onCertificate={() => setOpen({ at: "certificate", id: account.id })}
          onRemove={() => setOpen({ at: "disconnect", id: account.id })}
        />
      )}
      {open?.at === "edit" && account && isProviderAccount(account) && (
        <EditServiceDialog account={account} onClose={close} onChanged={reload} />
      )}
      {open?.at === "edit" && trunk && <SipDialog trunk={trunk} free={free} onClose={close} onDone={sipDone} />}
      {open?.at === "extension" && trunk && <SipDialog beside={trunk} free={free} onClose={close} onDone={sipDone} />}
      {open?.at === "sip" && (
        <SipDialog
          target={overview.lines.find((l) => l.id === open.line)}
          free={free}
          onClose={close}
          onDone={sipDone}
        />
      )}
      {open?.at === "certificate" && trunk && <CertificateDialog trunk={trunk} onClose={close} onChanged={reload} />}
      {open?.at === "disconnect" && account && (
        <DisconnectDialog account={account} overview={overview} calls={calls} onClose={close} onDone={reload} />
      )}
      {open?.at === "firstCalls" && (
        <FirstCalls
          number={open.number}
          record={settings.value("calls.record")}
          notice={notice.data}
          transcribe={mode}
          onRecord={(when) => void settings.put("calls.record", when)}
          onClose={close}
        />
      )}
      {open?.at === "limits" && usage && (
        <LimitsDialog usage={usage} settings={settings} onClose={close} onChanged={reload} />
      )}
      {open?.at === "notice" && notice.data && (
        <NoticeDialog scope={open.scope} notice={notice.data} onClose={close} onChanged={notice.reload} />
      )}
      {open?.at === "phrase" && notice.data && (
        <PhraseDialog notice={notice.data} settings={settings} onClose={close} onChanged={notice.reload} />
      )}
      {open?.at === "consent" && <ConsentDialog role={role} notice={notice.data} onClose={close} onChanged={changed} />}
      {open?.at === "sound" && (
        <SoundDialog settings={settings} sound={calls.sound} onClose={close} onChanged={reload} />
      )}
    </>
  )
}

export default function Numbers() {
  const ov = useQuery("numbers:overview", () => numbersOverview(), 60_000)
  const usage = useQuery("numbers:usage", () => numbersUsage(), 120_000)
  const cq = useQuery("calls:overview", () => callsOverview(), 30_000)
  const reloadCalls = cq.reload
  const registering = cq.data?.trunks.some((x) => x.state === "registering") === true
  useEffect(() => {
    if (!registering || !cq.updated) return undefined
    const timer = setTimeout(reloadCalls, REGISTERING_MS)
    return () => clearTimeout(timer)
  }, [registering, cq.updated, reloadCalls])
  const narrow = useNarrow()
  const part = new URLSearchParams(useLocation().split("?")[1]).get("part")
  const place = narrow && isPart(part) && ov.data && ov.data.accounts.length > 0 ? part : undefined
  const reload = () => {
    ov.reload()
    usage.reload()
    cq.reload()
  }
  return (
    <PageShell
      section="calls"
      pageKey={place ? `numbers:${place}` : "numbers"}
      title={place && t(parts[place])}
      onBack={place && (() => navigate(NUMBERS_PATH))}
      tabs={place ? undefined : callsTabs("numbers")}
    >
      {(ov.error && !ov.data) || (cq.error && !cq.data) ? <LoadError {...kitProps.loadError} onRetry={reload} /> : null}
      {ov.data && cq.data ? <Page overview={ov.data} calls={cq.data} usage={usage.data} reload={reload} /> : null}
    </PageShell>
  )
}
