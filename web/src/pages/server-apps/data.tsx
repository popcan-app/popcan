import { Button, FileIcon, Progress } from "@popcan/ui"
import { useEffect, useRef, useState } from "react"
import { serverAppsData, type ServerAppData, type ServerAppDataEntry } from "../../api/api.gen"
import { codeOf } from "../../api/problem"
import { t } from "../../i18n"
import { chosenFiles, droppedFiles, type Dropped } from "../../lib/dropped"
import { bytes, shortDate } from "../../lib/format"
import { Line, Lines } from "../../lib/page-parts"
import { useQuery } from "../../lib/use-query"
import { Act, Ask, Quiet } from "../settings/quiet"
import { tried } from "./bits"
import { sendData, type Sending } from "./data-upload"
import { Read } from "./failed"

const above = (path: string) => path.split("/").slice(0, -1).join("/")

/** The app's own folder, where large things go: what is in it, and the way in for files of any size. */
export function AppData({ app }: { app: string }) {
  const [path, setPath] = useState("")
  const [sent, setSent] = useState<{ name: string; share: number; left: number }>()
  const [there, setThere] = useState<{ files: readonly Dropped[]; name: string }>()
  const input = useRef<HTMLInputElement>(null)
  const sending = useRef<Sending>(undefined)
  const stopped = useRef(false)
  const q = useQuery(`server-app-data:${app}:${path}`, () => serverAppsData({ app, path }))
  useEffect(
    () => () => {
      stopped.current = true
      sending.current?.stop()
    },
    [],
  )

  const send = async (files: readonly Dropped[], over = false) => {
    stopped.current = false
    await tried(async () => {
      for (const [i, { path: name, file }] of files.entries()) {
        if (stopped.current) break
        const say = (share: number) => setSent({ name, share, left: files.length - i - 1 })
        say(0)
        const one = sendData(app, { path: path ? `${path}/${name}` : name, file, over: over && i === 0 }, say)
        sending.current = one
        try {
          await one.done
        } catch (e) {
          if (stopped.current) break
          if (codeOf(e) !== "there") throw e
          setThere({ files: files.slice(i), name })
          break
        }
      }
    })
    sending.current = undefined
    setSent(undefined)
    q.reload()
  }
  const begin = (files: readonly Dropped[]) => {
    if (files.length > 0 && !sending.current) void send(files)
  }
  const row = (e: ServerAppDataEntry) => (
    <li key={e.name}>
      <Line
        media={<FileIcon kind={e.folder ? "folder" : "other"} name={e.name} />}
        title={e.name}
        text={e.at > 0 ? shortDate(e.at) : undefined}
        end={e.folder ? undefined : bytes(e.size)}
        onOpen={e.folder ? () => setPath(path ? `${path}/${e.name}` : e.name) : undefined}
      />
    </li>
  )
  const drawn = (data: ServerAppData) => (
    <div className="grid min-w-0 gap-3">
      {data.free > 1 && <Quiet>{t("serverapps.data.free", { size: bytes(data.free) })}</Quiet>}
      {data.entries.length === 0 ? (
        <Quiet>{t("serverapps.data.empty")}</Quiet>
      ) : (
        <Lines aria-label={path || t("serverapps.data.title")}>{data.entries.map(row)}</Lines>
      )}
      {data.more && <Quiet>{t("serverapps.data.more")}</Quiet>}
    </div>
  )
  return (
    <section
      aria-label={t("serverapps.data.title")}
      className="grid min-w-0 gap-6"
      onDragOver={(e) => e.dataTransfer.types.includes("Files") && e.preventDefault()}
      onDrop={(e) => {
        e.preventDefault()
        void droppedFiles(e.dataTransfer).then(begin)
      }}
    >
      <Quiet>{t("serverapps.data.text")}</Quiet>
      <div className="flex min-w-0 flex-wrap items-center gap-3">
        <Act disabled={sent !== undefined} onClick={() => input.current?.click()}>
          {t("serverapps.data.add")}
        </Act>
        <span className="text-sm text-muted-foreground max-md:hidden">{t("serverapps.data.drop")}</span>
        <input
          ref={input}
          type="file"
          multiple
          hidden
          aria-label={t("serverapps.data.add")}
          onChange={(e) => {
            begin(chosenFiles(e.target.files))
            e.target.value = ""
          }}
        />
      </div>
      {sent && (
        <div className="grid min-w-0 gap-2 text-sm">
          <div className="flex min-w-0 items-center gap-3">
            <p role="status" className="min-w-0 flex-1 [overflow-wrap:anywhere]">
              {t("serverapps.data.sending", { name: sent.name, count: sent.left })}
            </p>
            <Button
              variant="quiet"
              onClick={() => {
                stopped.current = true
                sending.current?.stop()
              }}
            >
              {t("common.action.cancel")}
            </Button>
          </div>
          <Progress value={Math.round(sent.share * 100)} label={sent.name} />
          <p className="text-xs text-muted-foreground">{t("serverapps.data.stay")}</p>
        </div>
      )}
      {path && (
        <div className="flex min-w-0 items-center gap-3">
          <Act onClick={() => setPath(above(path))}>{t("serverapps.data.up")}</Act>
          <span dir="ltr" className="min-w-0 truncate font-mono text-xs text-muted-foreground" title={path}>
            {path}
          </span>
        </div>
      )}
      <Read q={q}>{drawn}</Read>
      <Ask
        open={there !== undefined}
        onClose={() => setThere(undefined)}
        title={t("serverapps.data.thereTitle", { name: there?.name ?? "" })}
        description={t("serverapps.data.thereText")}
        confirm={t("serverapps.data.replace")}
        tone="danger"
        onConfirm={() => {
          const again = there?.files
          setThere(undefined)
          if (again) void send(again, true)
        }}
      />
    </section>
  )
}
