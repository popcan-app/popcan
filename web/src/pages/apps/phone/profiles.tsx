import {
  Button,
  Dialog,
  DialogContent,
  Empty,
  Field,
  Input,
  LoadError,
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SettingsGroup,
  SettingsRow,
  Skeleton,
  Tag,
} from "@popcan/ui"
import { Users } from "lucide-react"
import { useState } from "react"
import {
  devicesProfilesCreate,
  devicesProfilesInstall,
  devicesProfilesList,
  devicesProfilesRemove,
  type DeviceAndroidProfile,
} from "../../../api/api.gen"
import { t } from "../../../i18n"
import { kitProps } from "../../../i18n/kit.gen"
import { useQuery } from "../../../lib/use-query"
import { ErrorLine, useAct } from "../../../lib/act"
import { Page, useReloadOn } from "../parts"
import { StorageNote } from "../storage-note"
import { Confirm, NeedsPhone, PhoneHead, type PhoneProps } from "./parts"

const profileIcon = <Users />

type Asked = { kind: "create" } | { kind: "add" | "delete"; profile: DeviceAndroidProfile }

export function profileName(p: DeviceAndroidProfile): string {
  if (p.user === 0) return t("apps.copy.mainName")
  return p.name || t("devices.profiles.user", { id: p.user })
}

export function ProfilesPage({ device, overview, live, reload }: PhoneProps) {
  const supported = device.features.includes("profiles")
  const profiles = useQuery(`device-profiles:${live && supported}`, () =>
    live && supported ? devicesProfilesList() : Promise.resolve([]),
  )
  useReloadOn(overview, profiles.reload)
  const [asked, setAsked] = useState<Asked>()
  const [name, setName] = useState("")
  const [pkg, setPkg] = useState("")
  const { busy, error, act } = useAct(() => {
    profiles.reload()
    reload()
  })
  const close = () => setAsked(undefined)
  const main = overview.apps.filter((a) => a.user === 0 && !a.system)
  const inside = (user: number) => overview.apps.filter((a) => a.user === user && !a.system)
  const missing = (user: number) => main.filter((a) => !inside(user).some((b) => b.package === a.package))
  const list = profiles.data ?? []
  const chosen = asked?.kind === "add" ? missing(asked.profile.user) : []
  return (
    <>
      <PhoneHead
        title={t("apps.phone.profiles.title")}
        actions={
          <Button
            variant="primary"
            loading={busy === "create"}
            disabled={!live || !supported || busy !== undefined}
            onClick={() => {
              setName("")
              setAsked({ kind: "create" })
            }}
          >
            {t("apps.phone.profiles.new")}
          </Button>
        }
      />
      <Page>
        <p className="text-sm text-muted-foreground">{t("apps.phone.profiles.text")}</p>
        <ErrorLine text={error} />
        {!live ? (
          <NeedsPhone overview={overview} reload={reload} text={t("apps.phone.profiles.needsPhone")} />
        ) : !supported ? (
          <Empty title={t("apps.phone.cannot")} description={t("apps.phone.cannotText")} />
        ) : profiles.error && !profiles.data ? (
          <LoadError {...kitProps.loadError} onRetry={profiles.reload} />
        ) : !profiles.data ? (
          <Skeleton className="h-40 w-full rounded-xl" />
        ) : (
          <>
            {list.map((p) => (
              <StorageNote key={p.user} profile={p} name={profileName(p)} reload={profiles.reload} />
            ))}
            <SettingsGroup>
              {list.map((p) => (
                <SettingsRow
                  key={p.user}
                  icon={profileIcon}
                  label={profileName(p)}
                  description={t("apps.phone.profiles.apps", { count: inside(p.user).length })}
                >
                  {p.running ? null : <Tag size="sm">{t("apps.phone.profiles.sleeps")}</Tag>}
                  {p.user >= 1 && p.user <= 999 ? (
                    <>
                      <Button
                        size="sm"
                        loading={busy === `add:${p.user}`}
                        disabled={busy !== undefined || missing(p.user).length === 0}
                        onClick={() => {
                          setPkg(missing(p.user)[0]?.package ?? "")
                          setAsked({ kind: "add", profile: p })
                        }}
                      >
                        {t("apps.phone.profiles.add")}
                      </Button>
                      <Button
                        size="sm"
                        variant="danger-ghost"
                        loading={busy === `delete:${p.user}`}
                        disabled={busy !== undefined}
                        onClick={() => setAsked({ kind: "delete", profile: p })}
                      >
                        {t("common.action.delete")}
                      </Button>
                    </>
                  ) : null}
                </SettingsRow>
              ))}
            </SettingsGroup>
          </>
        )}
      </Page>
      {asked?.kind === "delete" ? (
        <Confirm
          danger
          title={t("apps.phone.profiles.deleteTitle", { name: profileName(asked.profile) })}
          text={t("apps.phone.profiles.deleteText")}
          label={t("common.action.delete")}
          onConfirm={() => {
            close()
            act(`delete:${asked.profile.user}`, () => devicesProfilesRemove({ user: asked.profile.user }))
          }}
          onClose={close}
        />
      ) : null}
      <Dialog open={asked?.kind === "create"} onOpenChange={(open) => !open && close()}>
        <DialogContent
          {...kitProps.dialogContent}
          title={t("apps.phone.profiles.new")}
          description={t("apps.phone.profiles.newText")}
          footer={
            <Button type="submit" form="phone-profile" variant="primary">
              {t("common.action.add")}
            </Button>
          }
        >
          <form
            id="phone-profile"
            onSubmit={(e) => {
              e.preventDefault()
              close()
              act("create", () => devicesProfilesCreate(name.trim() ? { name: name.trim() } : {}))
            }}
          >
            <Field label={t("devices.new.name")}>
              <Input value={name} maxLength={64} onChange={(e) => setName(e.currentTarget.value)} />
            </Field>
          </form>
        </DialogContent>
      </Dialog>
      <Dialog open={asked?.kind === "add"} onOpenChange={(open) => !open && close()}>
        <DialogContent
          {...kitProps.dialogContent}
          title={t("apps.phone.profiles.add")}
          description={asked?.kind === "add" ? profileName(asked.profile) : undefined}
          footer={
            <Button type="submit" form="phone-profile-app" variant="primary" disabled={!pkg}>
              {t("common.action.add")}
            </Button>
          }
        >
          <form
            id="phone-profile-app"
            onSubmit={(e) => {
              e.preventDefault()
              if (asked?.kind !== "add" || !pkg) return
              const { user } = asked.profile
              close()
              act(`add:${user}`, () => devicesProfilesInstall({ user }, { package: pkg }))
            }}
          >
            <Field label={t("apps.phone.profiles.app")}>
              <Select value={pkg} onValueChange={setPkg}>
                <SelectTrigger />
                <SelectContent>
                  {chosen.map((a) => (
                    <SelectItem key={a.package} value={a.package}>
                      <bdi>{a.label || a.package}</bdi>
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </Field>
          </form>
        </DialogContent>
      </Dialog>
    </>
  )
}
