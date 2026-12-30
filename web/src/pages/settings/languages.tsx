import { ChevronRight } from "lucide-react"
import { useId, useMemo, useState, type MouseEvent } from "react"
import { speechLanguages, type SpeechLanguage, type SpeechLanguages } from "../../api/api.gen"
import { t } from "../../i18n"
import { kitProps } from "../../i18n/kit.gen"
import { bytes } from "../../lib/format"
import { Loaded } from "../../lib/loaded"
import { followLink } from "../../lib/router"
import { useHead } from "./head"
import { findLanguages, jobFor, languagePath, nearLanguages, underOwn } from "./languages-model"
import {
  failInPanel,
  Finder,
  JobProgress,
  LanguageLine,
  Native,
  NoLanguage,
  PlayButton,
  StopJob,
  useSamples,
  useSpeech,
  type Samples,
} from "./languages-parts"
import { Act, Group, NoRows, Quiet } from "./quiet"

const NEAR = 6

function OwnLanguage({
  language,
  all,
  samples,
  onChanged,
}: {
  language: SpeechLanguage
  all: SpeechLanguages
  samples: Samples
  onChanged: () => void
}) {
  const { code, name, own } = language
  const job = jobFor(all.jobs, code)
  const voice = own?.voice
  return (
    <li className="flex min-h-16 min-w-0 items-center gap-3 py-2">
      {voice ? (
        <PlayButton
          on={samples.playing === voice}
          play={t("speech.voice.playOf", { language: name })}
          stop={t("speech.voice.stopOf", { language: name })}
          onClick={() => samples.toggle(voice)}
        />
      ) : (
        <span className="size-9 shrink-0 max-md:size-11" />
      )}
      <div className="grid min-w-0 flex-1 gap-1">
        <a
          href={languagePath(code)}
          onClick={(e: MouseEvent<HTMLAnchorElement>) => followLink(e)}
          className="flex min-h-11 min-w-0 items-center gap-3 rounded-md text-start focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring"
        >
          <span className="grid min-w-0 flex-1 gap-px">
            <Native of={language} className="truncate text-start text-base font-medium" />
            <span className="text-sm text-muted-foreground [overflow-wrap:anywhere]">
              {own ? underOwn(language) : name === language.native ? "" : name}
            </span>
          </span>
          {!job && <ChevronRight aria-hidden className="size-4 shrink-0 text-muted-foreground rtl:-scale-x-100" />}
        </a>
        {job && <JobProgress job={job} language={name} />}
      </div>
      {job && <StopJob job={job} language={name} onStopped={onChanged} />}
    </li>
  )
}

function AddLanguage({ all }: { all: SpeechLanguages }) {
  const title = useId()
  const [query, setQuery] = useState("")
  const [open, setOpen] = useState(false)
  const isOwn = (l: SpeechLanguage) => l.own !== undefined || jobFor(all.jobs, l.code) !== undefined
  const free = all.languages.filter((l) => !isOwn(l))
  const asked = query.trim() !== ""
  const shown = asked
    ? findLanguages(all.languages, query)
    : open
      ? free
      : nearLanguages(free, navigator.languages, NEAR)
  return (
    <section aria-labelledby={title} className="grid min-w-0 gap-3">
      <h3 id={title} className="text-title font-medium">
        {t("speech.languages.add")}
      </h3>
      <Finder count={all.languages.length} query={query} onQuery={setQuery} />
      <p role="status" className="sr-only">
        {asked && shown.length > 0 ? kitProps.settingsMap.labels.found(shown.length) : ""}
      </p>
      {shown.length === 0 && asked ? (
        <NoLanguage query={query} />
      ) : (
        <ul
          aria-label={t(asked ? "speech.languages.found" : "speech.languages.list")}
          className="-mx-3 grid min-w-0 grid-cols-2 gap-x-3 max-md:grid-cols-1"
        >
          {shown.map((l) => (
            <LanguageLine key={l.code} language={l} chosen={isOwn(l)} />
          ))}
        </ul>
      )}
      {!asked && !open && shown.length < free.length && (
        <Act className="justify-self-start max-md:w-full" onClick={() => setOpen(true)}>
          {t("speech.languages.showAll", { count: free.length })}
        </Act>
      )}
    </section>
  )
}

/** The languages Popcan understands and speaks, and all the others it could. */
export function Languages() {
  useHead(useMemo(() => ({ description: t("speech.languages.about") }), []))
  const q = useSpeech(
    "speech-languages",
    () => speechLanguages(),
    (d) => d.jobs.length > 0,
  )
  const samples = useSamples(failInPanel)
  return (
    <Loaded q={q}>
      {(all) => {
        const mine = all.languages.filter((l) => l.own || jobFor(all.jobs, l.code))
        return (
          <>
            <Group title={t("speech.languages.yours")}>
              {mine.length === 0 ? (
                <NoRows>{t("speech.languages.none")}</NoRows>
              ) : (
                <ul aria-label={t("speech.languages.yours")} className="grid min-w-0 divide-y divide-border">
                  {mine.map((l) => (
                    <OwnLanguage key={l.code} language={l} all={all} samples={samples} onChanged={q.reload} />
                  ))}
                </ul>
              )}
              {all.disk > 0 && (
                <div className="py-3">
                  <Quiet>{t("speech.languages.total", { size: bytes(all.disk) })}</Quiet>
                </div>
              )}
            </Group>
            <AddLanguage all={all} />
          </>
        )
      }}
    </Loaded>
  )
}
