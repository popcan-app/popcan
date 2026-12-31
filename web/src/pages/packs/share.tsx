import {
  Checkbox,
  Empty,
  Field,
  Input,
  KeyValueGrid,
  LoadError,
  RadioGroup,
  RadioGroupItem,
  Textarea,
} from "@popcan/ui"
import { useId, useRef, useState, type ReactNode } from "react"
import {
  packsForkHost,
  packsForkSet,
  packsShareGet,
  packsShareSend,
  packsShareSet,
  packsSources,
  type PackFind,
  type PackFindAnswer,
  type PackShare,
  type PackShareEdit,
  type PackShareMattered,
} from "../../api/api.gen"
import { shareZip } from "../../api/pack-files"
import { ApiError } from "../../api/request"
import { t } from "../../i18n"
import { kitProps } from "../../i18n/kit.gen"
import { download } from "../../lib/download"
import { isWeb } from "../../lib/open-app"
import { Loaded } from "../../lib/loaded"
import { navigate } from "../../lib/router"
import { useQuery } from "../../lib/use-query"
import { PageShell } from "../../shell/page-shell"
import { Column, Notice, Out, Section } from "../server-apps/bits"
import { Act, Quiet } from "../settings/quiet"
import { skillPath } from "../skills-model"
import { WhatItCan } from "./card"
import { authorNames, skillsOf, tried } from "./model"
import { CopyText, Goes } from "./parts"
import { COMMUNITY, PACKS_PATH } from "./paths"

const WORKS = 1500
const SETTING = /^[a-z][a-zA-Z0-9]{0,39}$/

type Do = PackFindAnswer["do"]
type Run = (id: string, work: () => Promise<unknown>) => void

interface Part {
  s: PackShare
  busy: string | undefined
  save: (id: string, edit: PackShareEdit) => void
}

function Says({ s, busy, save }: Part) {
  const { header: h } = s
  const [name, setName] = useState(h.name)
  const [text, setText] = useState(h.text)
  const [news, setNews] = useState(h.news ?? "")
  const [readme, setReadme] = useState(s.readme)
  const [missed, setMissed] = useState(false)
  const same = name === h.name && text === h.text && news === (h.news ?? "") && readme === s.readme
  return (
    <Section title={t("packs.share.about.title")}>
      <form
        noValidate
        className="grid min-w-0 gap-4"
        onSubmit={(e) => {
          e.preventDefault()
          const ok = name.trim() !== "" && text.trim() !== ""
          setMissed(!ok)
          if (ok) save("about", { header: { ...h, name: name.trim(), text: text.trim(), news: news.trim() }, readme })
        }}
      >
        <Field
          label={t("packs.share.about.name")}
          error={missed && !name.trim() ? t("packs.share.about.nameMissing") : undefined}
        >
          <Input dir="auto" maxLength={40} value={name} onChange={(e) => setName(e.target.value)} />
        </Field>
        <Field
          label={t("packs.share.about.text")}
          error={missed && !text.trim() ? t("packs.share.about.textMissing") : undefined}
        >
          <Textarea dir="auto" rows={2} maxLength={140} value={text} onChange={(e) => setText(e.target.value)} />
        </Field>
        {h.version > 1 && (
          <Field label={t("packs.share.about.news")}>
            <Textarea dir="auto" rows={2} maxLength={300} value={news} onChange={(e) => setNews(e.target.value)} />
          </Field>
        )}
        <Field label={t("packs.share.about.readme")}>
          <Textarea dir="auto" rows={4} maxLength={16_000} value={readme} onChange={(e) => setReadme(e.target.value)} />
        </Field>
        <div>
          <Act type="submit" loading={busy === "about"} disabled={same}>
            {t("packs.share.about.save")}
          </Act>
        </div>
      </form>
    </Section>
  )
}

const keyOf = (f: PackFind) => `${f.file}:${f.line}:${f.text}`

/** What may be personal, each with its answer. The text itself stays on this page. */
function Finds({ s, busy, save }: Part) {
  const id = useId()
  const [dos, setDos] = useState<Readonly<Record<string, Do>>>({})
  const [names, setNames] = useState<Readonly<Record<string, string>>>({})
  const [missed, setMissed] = useState(false)
  if (s.finds.length === 0)
    return <p className="max-w-[62ch] text-sm text-muted-foreground">{t("packs.share.finds.none")}</p>
  const answered = s.finds.filter((f) => dos[keyOf(f)] !== undefined)
  const badName = (f: PackFind) => dos[keyOf(f)] === "setting" && !SETTING.test(names[keyOf(f)] ?? "")
  const answers = () =>
    answered.map((f): PackFindAnswer => {
      const what = dos[keyOf(f)] ?? "replace"
      return {
        file: f.file,
        line: f.line,
        kind: f.kind,
        text: f.text,
        do: what,
        ...(what === "setting" && { setting: names[keyOf(f)] ?? "" }),
      }
    })
  return (
    <Section title={t("packs.share.finds.title", { count: s.finds.length })} text={t("packs.share.finds.text")}>
      <ul className="grid min-w-0 divide-y divide-border border-y border-border">
        {s.finds.map((f, i) => {
          const k = keyOf(f)
          return (
            <li key={k} className="grid min-w-0 gap-3 py-4">
              <div className="grid min-w-0 gap-0.5" id={`${id}${i}`}>
                <span className="text-sm text-muted-foreground">{t(`packs.share.finds.kind.${f.kind}`)}</span>
                <bdi className="font-mono text-sm [overflow-wrap:anywhere]">{f.text}</bdi>
                <span className="text-xs text-muted-foreground [overflow-wrap:anywhere]">
                  {t("packs.share.finds.at", { file: f.file, line: f.line })}
                </span>
              </div>
              <RadioGroup
                variant="row"
                aria-labelledby={`${id}${i}`}
                value={dos[k] ?? ""}
                onValueChange={(next) => setDos({ ...dos, [k]: next as Do })}
              >
                {!f.secret && f.kind !== "secret" && (
                  <RadioGroupItem value="setting" label={t("packs.share.finds.setting")} />
                )}
                <RadioGroupItem value="replace" label={t("packs.share.finds.replace")} />
                {!f.secret && f.kind !== "secret" && (
                  <RadioGroupItem value="fine" label={t("packs.share.finds.fine")} />
                )}
              </RadioGroup>
              {dos[k] === "setting" && (
                <Field
                  label={t("packs.share.finds.settingName")}
                  description={t("packs.share.finds.settingHint")}
                  error={missed && badName(f) ? t("packs.share.finds.settingBad") : undefined}
                >
                  <Input
                    dir="ltr"
                    autoCapitalize="off"
                    autoComplete="off"
                    spellCheck={false}
                    maxLength={40}
                    value={names[k] ?? ""}
                    onChange={(e) => setNames({ ...names, [k]: e.target.value })}
                  />
                </Field>
              )}
            </li>
          )
        })}
      </ul>
      <div>
        <Act
          loading={busy === "finds"}
          disabled={answered.length === 0}
          onClick={() => {
            const bad = answered.some(badName)
            setMissed(bad)
            if (!bad) save("finds", { answers: answers() })
          }}
        >
          {t("packs.share.finds.save")}
        </Act>
      </div>
    </Section>
  )
}

const answerSays = (a: PackFindAnswer) => {
  if (a.do === "setting") return t("packs.share.answers.setting", { name: a.setting ?? "" })
  return a.do === "fine" ? t("packs.share.answers.fine", { file: a.file }) : t("packs.share.answers.replace")
}

/** What the owner decided stays in sight, so that a wrong answer can be taken back. */
function Answers({ s, busy, save }: Part) {
  if (s.answers.length + s.keep.length === 0) return null
  return (
    <Section title={t("packs.share.answers.title")}>
      <ul className="grid min-w-0 gap-2">
        {s.answers.map((a) => (
          <li
            key={`${a.kind ?? ""}:${a.file}:${a.text}`}
            className="flex min-w-0 flex-wrap items-center justify-between gap-x-3 gap-y-1"
          >
            <span className="grid min-w-0">
              <bdi className="font-mono text-sm [overflow-wrap:anywhere]">{a.text}</bdi>
              <span className="text-sm text-muted-foreground [overflow-wrap:anywhere]">{answerSays(a)}</span>
            </span>
            <Act
              aria-label={`${t("packs.share.answers.again")}: ${a.text}`}
              loading={busy === `again:${a.text}`}
              onClick={() => save(`again:${a.text}`, { answers: [{ ...a, do: "ask" }] })}
            >
              {t("packs.share.answers.again")}
            </Act>
          </li>
        ))}
        {s.keep.map((text) => (
          <li key={`keep:${text}`} className="flex min-w-0 flex-wrap items-center justify-between gap-x-3 gap-y-1">
            <bdi className="min-w-0 font-mono text-sm [overflow-wrap:anywhere]">{text}</bdi>
            <Act
              aria-label={`${t("packs.share.answers.again")}: ${text}`}
              loading={busy === `keep:${text}`}
              onClick={() => save(`keep:${text}`, { keep: s.keep.filter((x) => x !== text) })}
            >
              {t("packs.share.answers.again")}
            </Act>
          </li>
        ))}
      </ul>
    </Section>
  )
}

const Lines = ({ of }: { of: readonly string[] }) => (
  <ul className="grid min-w-0 list-disc gap-1 ps-4">
    {of.map((text) => (
      <li key={text} dir="auto" className="min-w-0 [overflow-wrap:anywhere]">
        {text}
      </li>
    ))}
  </ul>
)

function Public({ s }: { s: PackShare }) {
  return (
    <Section
      title={t("packs.share.public.title")}
      text={s.stayed.length > 0 ? t("packs.share.public.text") : t("packs.share.public.none")}
    >
      <Lines of={s.stayed} />
      {s.constants.length > 0 && (
        <>
          <h3 className="font-medium">{t("packs.share.constants.title")}</h3>
          <Lines of={s.constants} />
        </>
      )}
    </Section>
  )
}

/** One run whose take would only work with a real text of the owner in it. */
function Mattered({ of, s, busy, save }: Part & { of: PackShareMattered }) {
  const [ticked, setTicked] = useState<ReadonlySet<string>>(new Set())
  const id = `mattered:${of.function}`
  return (
    <Section title={t("packs.share.mattered.title", { name: of.function })} text={t("packs.share.mattered.text")}>
      <Ticks texts={of.texts} ticked={ticked} onTick={setTicked} />
      <div>
        <Act
          loading={busy === id}
          disabled={ticked.size === 0}
          onClick={() => save(id, { keep: [...new Set([...s.keep, ...ticked])] })}
        >
          {t("packs.share.mattered.save")}
        </Act>
      </div>
    </Section>
  )
}

function Ticks({
  texts,
  ticked,
  onTick,
}: {
  texts: readonly string[]
  ticked: ReadonlySet<string>
  onTick: (next: ReadonlySet<string>) => void
}) {
  return (
    <ul className="grid min-w-0 gap-1">
      {texts.map((text) => (
        <li key={text}>
          <label className="flex min-h-8 min-w-0 items-start gap-3 py-1 max-md:min-h-11">
            <Checkbox
              className="mt-0.5"
              checked={ticked.has(text)}
              onCheckedChange={(on) => {
                const next = new Set(ticked)
                if (on === true) next.add(text)
                else next.delete(text)
                onTick(next)
              }}
            />
            <span dir="auto" className="min-w-0 [overflow-wrap:anywhere]">
              {text}
            </span>
          </label>
        </li>
      ))}
    </ul>
  )
}

const asObject = (text: string): Record<string, unknown> | undefined => {
  try {
    const v: unknown = JSON.parse(text)
    return typeof v === "object" && v !== null && !Array.isArray(v) ? { ...v } : undefined
  } catch {
    return undefined
  }
}

/** A function without a take, with the press that runs it once. */
function Try({ name, s, busy, save }: Part & { name: string }) {
  const [text, setText] = useState("{}")
  const [bad, setBad] = useState(false)
  const failed = s.tried.find((x) => x.function === name)?.error
  return (
    <li className="grid min-w-0 gap-2 py-3">
      <span className="font-mono text-sm [overflow-wrap:anywhere]">{name}</span>
      {failed && <span className="text-sm [overflow-wrap:anywhere]">{failed}</span>}
      <Field
        label={t("packs.share.missing.give")}
        error={bad && !asObject(text) ? t("packs.share.missing.giveBad") : undefined}
      >
        <Input
          dir="ltr"
          autoCapitalize="off"
          autoComplete="off"
          spellCheck={false}
          value={text}
          onChange={(e) => setText(e.target.value)}
        />
      </Field>
      <div>
        <Act
          aria-label={t("packs.share.missing.tryOf", { name })}
          loading={busy === `try:${name}`}
          onClick={() => {
            const params = asObject(text)
            setBad(!params)
            if (params) save(`try:${name}`, { try: [{ function: name, params }] })
          }}
        >
          {t("packs.share.missing.try")}
        </Act>
      </div>
    </li>
  )
}

function Recipe({ s, busy, save }: Part) {
  const [text, setText] = useState(s.recipe ?? "")
  return (
    <Section title={t("packs.share.recipe.title")} text={t("packs.share.recipe.text")}>
      <Textarea
        dir="ltr"
        aria-label={t("packs.share.recipe.title")}
        className="font-mono"
        rows={8}
        spellCheck={false}
        value={text}
        onChange={(e) => setText(e.target.value)}
      />
      <div>
        <Act
          loading={busy === "recipe"}
          disabled={text === (s.recipe ?? "")}
          onClick={() => save("recipe", { recipe: text })}
        >
          {t("packs.share.recipe.save")}
        </Act>
      </div>
    </Section>
  )
}

function Goal({ s, save }: Part) {
  const q = useQuery("pack-sources", packsSources)
  const places = (q.data ?? []).filter((x) => !x.off)
  if (places.length < 2) return null
  return (
    <Section title={t("packs.share.source.title")} text={s.private ? t("packs.share.source.text") : undefined}>
      <RadioGroup
        variant="row"
        aria-label={t("packs.share.source.title")}
        value={s.source}
        onValueChange={(source) => save("source", { source })}
      >
        {places.map((x) => (
          <RadioGroupItem key={x.id} value={x.id} label={x.name} />
        ))}
      </RadioGroup>
    </Section>
  )
}

function Copy({ s, busy, run }: { s: PackShare; busy: string | undefined; run: Run }) {
  const { fork } = s
  const [edit, setEdit] = useState(false)
  const [address, setAddress] = useState(fork?.address ?? "")
  const [login, setLogin] = useState(fork?.login ?? "")
  const [missed, setMissed] = useState(false)
  const source = s.source || COMMUNITY
  if (fork?.address && !edit)
    return (
      <div className="grid min-w-0 gap-3">
        <div className="flex min-w-0 flex-wrap items-center gap-x-3 gap-y-2">
          <p className="[overflow-wrap:anywhere]">{t("packs.share.fork.is", { address: fork.address })}</p>
          <Act onClick={() => setEdit(true)}>{t("packs.share.fork.change")}</Act>
        </div>
        {fork.otherHostKey && (
          <Notice
            title={t("packs.sources.trustTitle")}
            end={
              <Act loading={busy === "host"} onClick={() => run("host", () => packsForkHost({ id: source }))}>
                {t("packs.sources.trust")}
              </Act>
            }
          >
            {t("packs.share.fork.trustText")}
          </Notice>
        )}
        <p className="max-w-[62ch] text-sm text-muted-foreground">{t("packs.share.fork.key")}</p>
        <CopyText text={fork.publicKey} label={t("packs.sources.keyCopy")} />
      </div>
    )
  return (
    <form
      noValidate
      className="grid min-w-0 gap-4"
      onSubmit={(e) => {
        e.preventDefault()
        const ok = address.trim() !== "" && login.trim() !== ""
        setMissed(!ok)
        if (ok)
          run("fork", () =>
            packsForkSet({ id: source }, { address: address.trim(), login: login.trim() }).then(() => setEdit(false)),
          )
      }}
    >
      <h3 className="font-medium">{t("packs.share.fork.title")}</h3>
      <Quiet>{t("packs.share.fork.text")}</Quiet>
      <Field
        label={t("packs.share.fork.address")}
        error={missed && !address.trim() ? t("packs.share.fork.bad") : undefined}
      >
        <Input
          dir="ltr"
          inputMode="url"
          autoCapitalize="off"
          autoComplete="off"
          spellCheck={false}
          maxLength={300}
          value={address}
          onChange={(e) => setAddress(e.target.value)}
        />
      </Field>
      <Field
        label={t("packs.share.fork.login")}
        description={t("packs.share.fork.loginHint")}
        error={missed && !login.trim() ? t("packs.share.fork.bad") : undefined}
      >
        <Input
          dir="ltr"
          autoCapitalize="off"
          autoComplete="off"
          spellCheck={false}
          maxLength={39}
          value={login}
          onChange={(e) => setLogin(e.target.value)}
        />
      </Field>
      <div>
        <Act type="submit" loading={busy === "fork"}>
          {t("packs.share.fork.save")}
        </Act>
      </div>
    </form>
  )
}

function Send({ s, busy, run }: { s: PackShare; busy: string | undefined; run: Run }) {
  const [agreed, setAgreed] = useState(false)
  const ready = s.ready === true
  if (s.compare && isWeb(s.compare))
    return (
      <Section title={t("packs.share.send.title")}>
        <p role="status">{t("packs.share.send.done")}</p>
        <p className="font-medium">
          <Out href={s.compare}>{t("packs.share.send.open")}</Out>
        </p>
      </Section>
    )
  const copyReady = Boolean(s.fork?.address) && !s.fork?.otherHostKey
  const waits = Boolean(s.agree) && !agreed
  return (
    <Section title={t("packs.share.send.title")} text={t("packs.share.send.text")}>
      <Copy key={s.fork?.address ?? ""} s={s} busy={busy} run={run} />
      {s.agree && (
        <div className="grid min-w-0 gap-3">
          <details className="min-w-0">
            <summary className="min-h-8 cursor-pointer py-1 text-sm font-medium max-md:min-h-11">
              {t("packs.share.send.agreement")}
            </summary>
            <p className="max-h-80 overflow-auto pt-2 text-sm whitespace-pre-wrap text-muted-foreground [overflow-wrap:anywhere]">
              {s.agree}
            </p>
          </details>
          <label className="flex min-h-8 items-center gap-3 max-md:min-h-11">
            <Checkbox checked={agreed} onCheckedChange={(on) => setAgreed(on === true)} />
            <span>{t("packs.share.send.agree")}</span>
          </label>
        </div>
      )}
      {!ready && <p className="text-sm text-muted-foreground">{t("packs.share.send.first")}</p>}
      {ready && waits && <p className="text-sm text-muted-foreground">{t("packs.share.send.agreeFirst")}</p>}
      <div className="flex min-w-0 flex-wrap items-center gap-2">
        <Act
          variant="neutral"
          loading={busy === "send"}
          disabled={!ready || !copyReady || waits}
          onClick={() =>
            run("send", () =>
              packsShareSend({ id: s.id }, { agreed: Boolean(s.agree) && agreed, digest: s.digest ?? "" }),
            )
          }
        >
          {t("packs.share.send.do")}
        </Act>
        <Act
          loading={busy === "zip"}
          disabled={!ready}
          onClick={() => run("zip", () => download(shareZip(s.id), `${s.header.id}.zip`))}
        >
          {t("packs.share.send.download")}
        </Act>
        <span className="text-sm text-muted-foreground">{t("packs.share.send.downloadText")}</span>
      </div>
    </Section>
  )
}

function Body({ s, busy, run }: { s: PackShare; busy: string | undefined; run: Run }) {
  const save = (id: string, edit: PackShareEdit) => run(id, () => packsShareSet({ id: s.id }, edit))
  const slug = s.slug || (skillsOf(s.can)[0] ?? s.header.id)
  const part = { s, busy, save }
  const { header: h } = s
  return (
    <>
      <Quiet>{t("packs.share.text")}</Quiet>
      {s.working && <p role="status">{t("packs.share.working")}</p>}
      {s.failed && (
        <Notice
          title={t("packs.share.failed.title")}
          end={
            <Act loading={busy === "failed"} onClick={() => save("failed", {})}>
              {t("packs.share.failed.again")}
            </Act>
          }
        >
          {s.failed}
        </Notice>
      )}
      {s.private && (
        <Notice title={t("packs.share.private.title")}>{t("packs.share.private.text", { name: s.private })}</Notice>
      )}
      {s.missing.length > 0 && (
        <Section title={t("packs.share.missing.title")} text={t("packs.share.missing.text")}>
          <ul className="grid min-w-0 divide-y divide-border border-y border-border">
            {s.missing.map((name) => (
              <Try key={name} name={name} {...part} />
            ))}
          </ul>
        </Section>
      )}
      {s.mattered.map((m) => (
        <Mattered key={`${m.function}:${m.texts.join("\n")}`} of={m} {...part} />
      ))}
      {s.problems.length > 0 && (
        <Notice
          title={t("packs.share.problems.title")}
          end={<Goes to={skillPath(slug)}>{t("packs.share.missing.skill")}</Goes>}
        >
          <p>{t("packs.share.problems.text")}</p>
          <ul className="mt-2 grid list-disc gap-1 ps-4">
            {s.problems.map((p) => (
              <li key={`${p.file}:${p.line ?? 0}:${p.code}`} className="[overflow-wrap:anywhere]">
                <bdi>{p.line ? t("packs.problem.at", { file: p.file, line: p.line }) : p.file}</bdi>
                {": "}
                <bdi>{p.text}</bdi>
              </li>
            ))}
          </ul>
        </Notice>
      )}
      <Says key={`says:${h.name}:${h.text}:${h.news ?? ""}:${s.readme}`} {...part} />
      {h.server && <Recipe key={`recipe:${s.recipe ?? ""}`} {...part} />}
      <Finds key={`finds:${s.finds.map(keyOf).join()}`} {...part} />
      <Answers {...part} />
      {s.leftOut.length > 0 && (
        <Section title={t("packs.share.leftOut.title")} text={t("packs.share.leftOut.text")}>
          <Lines of={s.leftOut} />
        </Section>
      )}
      {s.look.length > 0 && (
        <Section title={t("packs.share.look.title")}>
          <Lines of={s.look} />
        </Section>
      )}
      <Public s={s} />
      <Section title={t("packs.share.card")}>
        <KeyValueGrid
          layout="rows"
          className="gap-y-3 text-base"
          items={[
            { label: t("packs.share.about.name"), value: <bdi>{h.name}</bdi> },
            { label: t("packs.about.authors"), value: <bdi>{authorNames(h.authors)}</bdi> },
            { label: t("packs.about.version"), value: String(h.version) },
            { label: t("packs.about.licence"), value: h.licence || t("packs.about.licenceNone") },
          ]}
        />
        <WhatItCan can={s.can} />
      </Section>
      <Goal {...part} />
      <Send s={s} busy={busy} run={run} />
    </>
  )
}

/** Before something of the owner goes out: what others will read, what was found in it, and the two ways to give it away. */
export function SharePage({ id }: { id: string }) {
  const [working, setWorking] = useState(false)
  const q = useQuery(`pack-share:${id}`, () => packsShareGet({ id }), working ? WORKS : 0)
  if (q.data && Boolean(q.data.working) !== working) setWorking(Boolean(q.data.working))
  const [busy, setBusy] = useState<string>()
  const running = useRef(false)
  const gone = q.error instanceof ApiError && q.error.status === 404
  const run: Run = (what, work) => {
    if (running.current) return
    running.current = true
    setBusy(what)
    void tried(work).then(() => {
      running.current = false
      setBusy(undefined)
      q.reload()
    })
  }
  const s = q.data
  let body: ReactNode
  if (gone)
    body = <Empty title={t("packs.share.gone")} action={<Goes to={skillPath("")}>{t("packs.write.skills")}</Goes>} />
  else if (!s && q.error) body = <LoadError {...kitProps.loadError} onRetry={q.reload} />
  else body = <Loaded q={q}>{(data) => <Body s={data} busy={busy} run={run} />}</Loaded>
  return (
    <PageShell
      section="apps"
      pageKey={`pack-share:${id}`}
      title={s ? t("packs.share.title", { name: s.header.name }) : t("packs.share.do")}
      unnamed={!s && !gone}
      onBack={() => navigate(s ? skillPath(s.slug || s.header.id) : PACKS_PATH)}
      backLabel={t("common.action.back")}
    >
      <Column>{body}</Column>
    </PageShell>
  )
}
