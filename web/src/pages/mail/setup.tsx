import {
  AlertDialog,
  AlertDialogContent,
  Button,
  Checkbox,
  Dialog,
  DialogContent,
  LinkRow,
  MoreMenu,
  RadioGroup,
  RadioGroupItem,
  StatusLabel,
} from "@popcan/ui"
import { Collapse } from "@popcan/ui/motion"
import { useState } from "react"
import {
  mailAccountsAgents,
  mailAccountsDelete,
  mailAccountsSync,
  mailAccountsUpdate,
  settingsList,
  type MailAccount,
} from "../../api/api.gen"
import { t, type MessageKey } from "../../i18n"
import { kitProps } from "../../i18n/kit.gen"
import { attempt, ErrorLine, errorText } from "../../lib/act"
import { when } from "../../lib/format"
import { navigate } from "../../lib/router"
import { useNow } from "../../lib/use-now"
import { useQuery } from "../../lib/use-query"
import { settingMap } from "../agent-model"
import { QUESTIONS, SEND } from "../settings/agent-policy-model"
import { limitsPath } from "../settings/send-limits-model"
import { Aliases } from "./aliases"
import {
  BOX_PROBLEMS,
  boxProblem,
  formOf,
  inputOf,
  seenBy,
  shownToAgents,
  toggleId,
  type BoxProblem,
  type Seen,
} from "./mail-model"
import { MailboxDialog } from "./mailbox-dialog"
import { Column, Row, Rows, Section, soft, tallButton, tallButtons, tap, Trouble } from "./parts"

const linkRow = "rounded-none px-0 py-2.5"
const READ = "agents.read"

type Busy = "check" | "switch"

function MailboxRow({
  box,
  onEdit,
  onRemove,
  onAgents,
  onChanged,
}: {
  box: MailAccount
  onEdit: () => void
  onRemove: () => void
  onAgents: () => void
  onChanged: () => void
}) {
  const now = useNow(60_000)
  const [busy, setBusy] = useState<Busy>()
  const [failed, setFailed] = useState<{ why?: BoxProblem; text: string }>()
  const run = (kind: Busy, ask: () => Promise<unknown>) => {
    setBusy(kind)
    setFailed(undefined)
    ask()
      .catch((e: unknown) => {
        const why = boxProblem(e)
        if (kind === "switch" || !why) setFailed({ why, text: why ? t(BOX_PROBLEMS[why].title) : errorText(e) })
      })
      .finally(() => {
        setBusy(undefined)
        onChanged()
      })
  }
  const check = () => run("check", () => mailAccountsSync({ id: box.id }))
  const turn = () => run("switch", () => mailAccountsUpdate({ id: box.id }, inputOf(formOf(box), !box.enabled)))
  const problem = box.enabled && !busy && box.error ? BOX_PROBLEMS[box.error] : undefined
  const last = box.syncedAt ? when(box.syncedAt, now) : undefined
  const state = busy
    ? t("mailp.box.checking")
    : !box.enabled
      ? t("mailp.box.off")
      : last
        ? t("mailp.box.checked", { time: last })
        : t("mailp.box.first")
  return (
    <Row
      title={box.name}
      detail={box.canSend ? t("mailp.box.sends", { address: box.address }) : box.address}
      note={
        <>
          {problem && (
            <Trouble title={t(problem.title)}>
              {t(problem.text)}
              {last && (
                <span className="whitespace-nowrap text-muted-foreground">
                  {" "}
                  {t("mailp.box.lastTry", { time: last })}
                </span>
              )}
            </Trouble>
          )}
          {failed && <Trouble title={failed.text}>{failed.why && t(BOX_PROBLEMS[failed.why].text)}</Trouble>}
          {box.agents === "new" && (
            <p className="mt-1 text-xs">
              {t("mailp.box.unanswered")}{" "}
              <button
                type="button"
                className="relative rounded-xs font-medium underline decoration-border underline-offset-4 outline-hidden before:absolute before:-inset-x-2 before:-inset-y-3 hover:decoration-current focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring"
                onClick={onAgents}
              >
                {t("mailp.box.answer")}
              </button>
            </p>
          )}
        </>
      }
      end={
        <MoreMenu
          size="md"
          className="max-md:size-11"
          label={t("mailp.box.more", { name: box.name })}
          disabled={busy !== undefined}
          items={[
            { id: "edit", label: t("common.action.edit"), onSelect: onEdit },
            ...(box.enabled ? [{ id: "check", label: t("mailp.box.check"), onSelect: check }] : []),
            { id: "switch", label: t(box.enabled ? "mailp.box.turnOff" : "mailp.box.turnOn"), onSelect: turn },
            {
              id: "remove",
              label: t("common.action.remove"),
              tone: "danger" as const,
              separated: true,
              onSelect: onRemove,
            },
          ]}
        />
      }
    >
      {problem ? (
        <Button variant="ghost" className={soft} onClick={problem.edit ? onEdit : check}>
          {t(problem.action)}
        </Button>
      ) : (
        <StatusLabel
          role="status"
          status={busy ? "busy" : box.enabled ? "ok" : "off"}
          className="text-xs text-muted-foreground tabular-nums"
        >
          {state}
        </StatusLabel>
      )}
    </Row>
  )
}

function AgentBoxes({
  boxes,
  onClose,
  onSaved,
}: {
  boxes: readonly MailAccount[]
  onClose: () => void
  onSaved: () => void
}) {
  const [every, setEvery] = useState(() => seenBy(boxes) === "every")
  const [picked, setPicked] = useState<readonly string[]>(() => shownToAgents(boxes))
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string>()
  const save = () => {
    const see: Seen = every ? "every" : picked.length > 0 ? "some" : "none"
    setBusy(true)
    setError(undefined)
    mailAccountsAgents(see === "some" ? { see, mailboxes: [...picked] } : { see })
      .then(() => {
        onSaved()
        onClose()
      })
      .catch((e: unknown) => {
        setError(errorText(e))
        setBusy(false)
      })
  }
  return (
    <DialogContent
      {...kitProps.dialogContent}
      title={t("mailp.agents.title")}
      description={t("mailp.agents.text")}
      footer={
        <>
          <Button className={tallButton} onClick={onClose}>
            {t("common.action.cancel")}
          </Button>
          <Button variant="neutral" className={tallButton} loading={busy} onClick={save}>
            {t("common.action.save")}
          </Button>
        </>
      }
    >
      <RadioGroup
        aria-label={t("mailp.agents.title")}
        value={every ? "every" : "some"}
        onValueChange={(next) => setEvery(next === "every")}
        className="pt-2 max-md:*:min-h-11 max-md:*:items-center"
      >
        <RadioGroupItem value="every" label={t("mailp.agents.every")} />
        <RadioGroupItem value="some" label={t("mailp.agents.some")} />
      </RadioGroup>
      <Collapse open={!every}>
        <ul className="mt-3 grid min-w-0 border-t border-border *:border-b *:border-border">
          {boxes.map(({ id, name, address }) => (
            <li key={id}>
              <label className="flex min-h-14 min-w-0 cursor-pointer items-center gap-3 py-2">
                <Checkbox
                  checked={picked.includes(id)}
                  onCheckedChange={(on) => setPicked(toggleId(picked, id, on === true))}
                />
                <span className="grid min-w-0">
                  <span dir="auto" className="truncate text-base font-medium">
                    {name}
                  </span>
                  <span className="truncate text-muted-foreground">{address}</span>
                </span>
              </label>
            </li>
          ))}
        </ul>
        <p role="status" className="min-h-9 pt-3 text-muted-foreground">
          {picked.length === 0 && t("mailp.agents.noneChosen")}
        </p>
      </Collapse>
      <p className="pt-2 pb-1 text-muted-foreground">{t("mailp.agents.later")}</p>
      <ErrorLine text={error} />
    </DialogContent>
  )
}

const STEPS = [
  ["mailp.finds.login.title", "mailp.finds.login.text"],
  ["mailp.finds.alias.title", "mailp.finds.alias.text"],
  ["mailp.finds.fresh.title", "mailp.finds.fresh.text"],
] as const satisfies readonly (readonly [MessageKey, MessageKey])[]

function Finds() {
  return (
    <Section title={t("mailp.finds.title")} lead={t("mailp.finds.lead")}>
      <ol className="grid min-w-0 gap-4 pt-1">
        {STEPS.map(([title, text], index) => (
          <li key={title} className="grid min-w-0 grid-cols-[2rem_minmax(0,1fr)] items-baseline">
            <span aria-hidden className="text-title font-medium text-muted-foreground tabular-nums">
              {index + 1}
            </span>
            <div className="grid gap-0.5">
              <p className="text-sm font-medium">{t(title)}</p>
              <p className="text-xs text-pretty text-muted-foreground">{t(text)}</p>
            </div>
          </li>
        ))}
      </ol>
      <p className="border-t border-border pt-4 text-sm text-pretty text-muted-foreground">{t("mailp.finds.none")}</p>
    </Section>
  )
}

function useAnswers() {
  const settings = useQuery("settings", () => settingsList())
  const map = settingMap(settings.data)
  return (key: string) => {
    const answer = QUESTIONS.find((q) => q.key === key)?.answers.find((a) => a.value === map.get(key)?.value)
    return answer && t(answer.label)
  }
}

export function SetUp({ accounts, onChanged }: { accounts: readonly MailAccount[]; onChanged: () => void }) {
  const [dialog, setDialog] = useState<{ is: "connect" | "agents" } | { is: "edit" | "remove"; box: MailAccount }>()
  const answers = useAnswers()
  const close = () => setDialog(undefined)
  const box = dialog && "box" in dialog ? dialog.box : undefined
  const seen = seenBy(accounts)
  const names = accounts.filter((a) => a.agents === "yes").map((a) => a.name)
  const blind = accounts.length > 0 && seen === "none"
  const lastSeen = accounts.length > 1 && box?.agents === "yes" && names.length === 1
  return (
    <Column title={t("mailp.setup.title")}>
      <Section
        title={t("mailp.setup.boxes")}
        lead={t("mailp.setup.lead")}
        action={
          <Button variant="neutral" className={tap} onClick={() => setDialog({ is: "connect" })}>
            {t("mailp.dialog.connect")}
          </Button>
        }
      >
        {accounts.length > 0 ? (
          <Rows label={t("mailp.setup.boxes")}>
            {accounts.map((a) => (
              <MailboxRow
                key={a.id}
                box={a}
                onEdit={() => setDialog({ is: "edit", box: a })}
                onRemove={() => setDialog({ is: "remove", box: a })}
                onAgents={() => setDialog({ is: "agents" })}
                onChanged={onChanged}
              />
            ))}
          </Rows>
        ) : (
          <p className="border-y border-border py-4 text-sm text-muted-foreground">{t("mailp.setup.none")}</p>
        )}
      </Section>

      <Aliases />

      <Section title={t("mailp.may.title")}>
        <ul className="grid min-w-0 border-t border-border *:border-b *:border-border">
          <LinkRow
            className={linkRow}
            label={t("mailp.may.see")}
            value={
              accounts.length === 0
                ? t("mailp.may.noBox")
                : seen === "every"
                  ? t("mailp.may.every")
                  : seen === "none"
                    ? t("mailp.may.none")
                    : names.join(", ")
            }
            warning={blind ? t("mailp.may.blind") : undefined}
            disabled={accounts.length === 0}
            onClick={() => setDialog({ is: "agents" })}
          />
          <LinkRow
            className={linkRow}
            label={t("approvals.read.label")}
            value={answers(READ)}
            onClick={() => navigate(limitsPath)}
          />
          <LinkRow
            className={linkRow}
            label={t("approvals.send.label")}
            value={answers(SEND)}
            onClick={() => navigate(limitsPath)}
          />
        </ul>
      </Section>

      <Finds />

      <MailboxDialog
        open={dialog?.is === "connect" || dialog?.is === "edit"}
        box={dialog?.is === "edit" ? box : undefined}
        onClose={close}
        onSaved={onChanged}
      />
      <Dialog open={dialog?.is === "agents"} onOpenChange={(open) => !open && close()}>
        {dialog?.is === "agents" && <AgentBoxes boxes={accounts} onClose={close} onSaved={onChanged} />}
      </Dialog>
      <AlertDialog open={dialog?.is === "remove"} onOpenChange={(open) => !open && close()}>
        <AlertDialogContent
          {...kitProps.alertDialogContent}
          className={tallButtons}
          title={t("mailp.remove.title", { name: box?.name ?? "" })}
          description={[t("mailp.remove.text"), lastSeen && t("mailp.remove.last")].filter(Boolean).join(" ")}
          confirmLabel={t("common.action.remove")}
          onConfirm={() => box && void attempt(() => mailAccountsDelete({ id: box.id })).then(onChanged)}
        />
      </AlertDialog>
    </Column>
  )
}
