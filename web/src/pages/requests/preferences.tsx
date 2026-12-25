import { Button, Dialog, DialogClose, DialogContent, LoadError } from "@popcan/ui"
import { inboxGrantsList, inboxMutesList, inboxUnmute } from "../../api/api.gen"
import { t } from "../../i18n"
import { kitProps } from "../../i18n/kit.gen"
import { useAct, ErrorLine } from "../../lib/act"
import { shortDate } from "../../lib/format"
import { navigate } from "../../lib/router"
import { useQuery } from "../../lib/use-query"
import { limitsPath } from "../settings/send-limits-model"
import { settingsPath } from "./inbox-model"

const soft = "bg-hover max-md:min-h-11"

function Lists() {
  const mutes = useQuery("inbox-mutes", () => inboxMutesList())
  const grants = useQuery("inbox-grants", () => inboxGrantsList())
  const { busy, error, act } = useAct(mutes.reload)
  return (
    <div className="grid min-w-0 gap-6 pt-2">
      <section aria-label={t("requests.prefs.muted")} className="min-w-0">
        <h3 className="text-sm font-medium">{t("requests.prefs.muted")}</h3>
        <p className="text-xs text-muted-foreground">{t("requests.prefs.mutedHint")}</p>
        {mutes.data?.length === 0 ? (
          <p role="status" className="py-3 text-sm text-muted-foreground">
            {t("requests.prefs.mutedNone")}
          </p>
        ) : mutes.data ? (
          <ul className="min-w-0 pt-1">
            {mutes.data.map((m) => (
              <li
                key={m.senderKey}
                className="flex min-h-13 min-w-0 items-center gap-3 border-b border-border py-1.5 last:border-b-0"
              >
                <span className="grid min-w-0 flex-1">
                  <span dir="auto" className="min-w-0 truncate text-sm">
                    {m.sender || m.senderKey}
                  </span>
                  <span className="min-w-0 truncate text-xs text-muted-foreground">
                    {t("inbox.prefs.since", { date: shortDate(m.createdAt) })}
                  </span>
                </span>
                <Button
                  variant="ghost"
                  aria-label={`${t("inbox.prefs.unmute")}: ${m.sender || m.senderKey}`}
                  className={soft}
                  disabled={busy !== undefined}
                  onClick={() => act(m.senderKey, () => inboxUnmute({ key: m.senderKey }))}
                >
                  {t("inbox.prefs.unmute")}
                </Button>
              </li>
            ))}
          </ul>
        ) : mutes.error ? (
          <LoadError {...kitProps.loadError} onRetry={mutes.reload} />
        ) : null}
        <ErrorLine text={error} />
      </section>
      <div className="grid min-w-0 gap-2 border-t border-border pt-4">
        {grants.data && (
          <div className="flex min-w-0 items-center gap-3">
            <p className="min-w-0 flex-1 text-sm">{t("requests.prefs.always", { count: grants.data.length })}</p>
            <Button variant="ghost" className={soft} onClick={() => navigate(limitsPath)}>
              {t("requests.prefs.open")}
            </Button>
          </div>
        )}
        <div className="flex min-w-0 items-center gap-3">
          <p className="min-w-0 flex-1 text-sm">{t("requests.prefs.notify")}</p>
          <Button
            variant="ghost"
            className={soft}
            aria-label={`${t("requests.prefs.open")}: ${t("requests.prefs.notify")}`}
            onClick={() => navigate(settingsPath)}
          >
            {t("requests.prefs.open")}
          </Button>
        </div>
      </div>
    </div>
  )
}

export function Preferences({ open, onOpenChange }: { open: boolean; onOpenChange: (open: boolean) => void }) {
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent
        {...kitProps.dialogContent}
        title={t("requests.prefs.title")}
        footer={
          <DialogClose asChild>
            <Button variant="neutral" className="max-md:min-h-11">
              {t("requests.prefs.close")}
            </Button>
          </DialogClose>
        }
      >
        <Lists />
      </DialogContent>
    </Dialog>
  )
}
