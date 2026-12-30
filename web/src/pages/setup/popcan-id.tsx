import { Button, RecoveryPhraseGrid } from "@popcan/ui"
import { useEffect, useEffectEvent, useId, useState, type ReactNode } from "react"
import { linkIdKept, linkIdWords, linkStatus, statsGet } from "../../api/api.gen"
import { t } from "../../i18n"
import { kitProps } from "../../i18n/kit.gen"
import { copyText, errorText } from "../../lib/act"
import { navigate } from "../../lib/router"
import { useQuery } from "../../lib/use-query"
import { needsReauth, Reauth } from "../../shell/reauth"
import { phraseWords } from "../settings/link-id-model"
import { settingsPath } from "../settings/map"
import type { Topic } from "./dialog"
import { Note, Read, wide } from "./parts"
import { NewsLine } from "./steps-phone"

/** What passes between the server and popcan.app, in one line and without a choice. */
export function PopcanLine({ enabled, open }: { enabled: boolean; open: (topic: Topic) => void }) {
  const stats = useQuery("setup:stats", () => statsGet())
  if (!enabled || stats.error || (stats.data && !stats.data.on)) return <NewsLine enabled={enabled} open={open} />
  if (!stats.data) return null
  return (
    <div className="grid justify-items-start">
      <Note>{t("stats.setup.line")}</Note>
      <Read onClick={() => open("popcan")}>{t("stats.setup.see")}</Read>
    </div>
  )
}

const openPopcan = () => navigate(settingsPath("advanced/popcan"))

function Words({ onKept }: { onKept: () => void }) {
  const [words, setWords] = useState<string[]>()
  const [closed, setClosed] = useState(false)
  const [copied, setCopied] = useState(false)
  const [error, setError] = useState<string>()
  const [again, setAgain] = useState<() => void>()
  const [later, setLater] = useState(false)
  const show = () =>
    linkIdWords().then(
      (id) => {
        setClosed(false)
        setWords(phraseWords(id.phrase))
      },
      (e: unknown) => {
        setClosed(true)
        if (!needsReauth(e)) setError(errorText(e))
        return needsReauth(e)
      },
    )
  const first = useEffectEvent(() => void show())
  useEffect(() => first(), [])
  const ask = () => {
    setError(undefined)
    void show().then((old) => {
      if (old) setAgain(() => ask)
    })
  }
  const run = (job: () => Promise<unknown>) => {
    setError(undefined)
    job().catch((e: unknown) => setError(errorText(e)))
  }
  if (later) return <Note>{t("linkid.words.laterText")}</Note>
  return (
    <>
      <Note>{t("linkid.words.text")}</Note>
      {words ? (
        <>
          <RecoveryPhraseGrid
            {...kitProps.recoveryPhraseGrid}
            words={words}
            copied={copied}
            onCopy={() => run(() => copyText(words.join(" ")).then(() => setCopied(true)))}
          />
          <Note>{t("linkid.words.warning")}</Note>
          <div className="flex min-w-0 flex-wrap gap-2">
            <Button className={wide} onClick={() => run(() => linkIdKept().then(onKept))}>
              {t("linkid.words.kept")}
            </Button>
            <Button variant="ghost" className={wide} onClick={() => setLater(true)}>
              {t("linkid.words.later")}
            </Button>
          </div>
        </>
      ) : closed ? (
        <Button className={`${wide} justify-self-start`} onClick={ask}>
          {t("linkid.words.show")}
        </Button>
      ) : (
        <p role="status" className="text-base text-muted-foreground">
          {t("app.loading")}
        </p>
      )}
      <p role="alert" className="text-base text-danger empty:hidden [overflow-wrap:anywhere]">
        {error}
      </p>
      <Read onClick={openPopcan}>{t("linkid.words.restore")}</Read>
      <Reauth
        open={again !== undefined}
        onOpenChange={(open) => !open && setAgain(undefined)}
        onDone={() => again?.()}
      />
    </>
  )
}

function Part({ children }: { children: ReactNode }) {
  const id = useId()
  return (
    <section aria-labelledby={id} className="grid min-w-0 gap-3">
      <h2 id={id} className="text-base font-medium text-muted-foreground">
        {t("linkid.words.title")}
      </h2>
      {children}
    </section>
  )
}

/** The 12 words of the ID that came with the setup, until the owner says that they are kept. */
export function PopcanId() {
  const link = useQuery("setup:link", () => linkStatus())
  const s = link.data
  if (!s?.enabled || (s.identity && s.wordsKept)) return null
  return (
    <Part>
      {s.identity ? (
        <Words onKept={link.reload} />
      ) : (
        <>
          <Note>{t("linkid.words.failed")}</Note>
          <Read onClick={openPopcan}>{t("achievements.off.action")}</Read>
        </>
      )}
    </Part>
  )
}
