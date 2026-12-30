import {
  AppIcon,
  Button,
  Callout,
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
  type MoreMenuItem,
} from "@popcan/ui"
import { Send } from "lucide-react"
import { useRef, useState } from "react"
import { filesSend, filesTakers, type ServerAppTaker } from "../../api/api.gen"
import { t } from "../../i18n"
import { useQuery } from "../../lib/use-query"
import { nameOf } from "../files-model"
import { serverAppPath } from "../server-apps/paths"
import { refusedBy, type Sending } from "./model"

export interface Sender {
  takers: readonly ServerAppTaker[]
  last: Sending | undefined
  send: (path: string, taker: ServerAppTaker) => void
}

/** The apps on the server that take files, and what became of the last file sent to one. */
export function useSender(): Sender {
  const takers = useQuery("files-takers", () => filesTakers()).data ?? []
  const [last, setLast] = useState<Sending>()
  const turn = useRef(0)
  const send = (path: string, taker: ServerAppTaker) => {
    const mine = ++turn.current
    const show = (now: Pick<Sending, "state" | "why">) => mine === turn.current && setLast({ path, taker, ...now })
    show({ state: "sending" })
    filesSend({ path, app: taker.app }).then(
      () => show({ state: "sent" }),
      (e: unknown) => show(refusedBy(e)),
    )
  }
  return { takers, last, send }
}

export const sendItems = (sender: Sender, path: string): MoreMenuItem[] =>
  sender.takers.map((taker, i) => ({
    id: `send:${taker.app}`,
    label: t("files.send.to", { app: taker.title }),
    icon: <AppIcon name={taker.title} src={taker.iconPath} size="sm" />,
    separated: i === 0,
    onSelect: () => sender.send(path, taker),
  }))

export function SendButton({ sender, path }: { sender: Sender; path: string }) {
  const { takers, last, send } = sender
  const busy = last?.path === path && last.state === "sending"
  const [only] = takers
  if (!only) return null
  if (takers.length === 1)
    return (
      <Button size="sm" loading={busy} onClick={() => send(path, only)}>
        <Send aria-hidden />
        <span className="truncate">{t("files.send.to", { app: only.title })}</span>
      </Button>
    )
  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <Button size="sm" loading={busy}>
          <Send aria-hidden />
          <span className="truncate">{t("files.send.menu")}</span>
        </Button>
      </DropdownMenuTrigger>
      <DropdownMenuContent>
        {takers.map((taker) => (
          <DropdownMenuItem key={taker.app} onSelect={() => send(path, taker)}>
            <AppIcon name={taker.title} src={taker.iconPath} size="sm" />
            {taker.title}
          </DropdownMenuItem>
        ))}
      </DropdownMenuContent>
    </DropdownMenu>
  )
}

const tones = { sending: "neutral", sent: "success", off: "warn", failed: "danger" } as const

export function SendNote({ sender, path }: { sender: Sender; path: string }) {
  const last = sender.last?.path === path ? sender.last : undefined
  const said = { app: last?.taker.title ?? "", name: nameOf(path) }
  return (
    <div role="status" className="min-w-0 px-3.5 pb-3.5 empty:hidden">
      {last && (
        <Callout
          role="presentation"
          tone={tones[last.state]}
          title={
            <span dir="auto" className="[overflow-wrap:anywhere]">
              {last.state === "off" ? t("files.send.off", { app: said.app }) : t(`files.send.${last.state}`, said)}
            </span>
          }
          actions={
            last.state === "sending" ? undefined : (
              <>
                {last.state !== "sent" && (
                  <Button size="sm" onClick={() => sender.send(path, last.taker)}>
                    {t("files.send.again")}
                  </Button>
                )}
                {last.state !== "failed" && (
                  <Button size="sm" variant="ghost" asChild>
                    <a href={serverAppPath(last.taker.app)}>{t("files.send.open", { app: said.app })}</a>
                  </Button>
                )}
              </>
            )
          }
        >
          {last.why}
        </Callout>
      )}
    </div>
  )
}
