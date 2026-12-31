import { useState } from "react"
import { deviceKeysCreate, deviceKeysEnd, deviceKeysList, type NewDeviceKey } from "../../api/api.gen"
import { useQuery } from "../../lib/use-query"
import { KeyList, NameDialog, ReadyDialog } from "../device-keys/parts"
import { tried } from "./bits"

/** The keys of devices that open an app, those of the household too. */
export function AppKeys({ app }: { app: { id: string; title: string } }) {
  const { data, reload } = useQuery(`server-app-keys:${app.id}`, () => deviceKeysList({ app: app.id }))
  const [naming, setNaming] = useState(false)
  const [made, setMade] = useState<NewDeviceKey>()
  if (!data) return null
  const make = (name: string) => {
    setNaming(false)
    void tried(async () => {
      setMade(await deviceKeysCreate({ app: app.id }, { name }))
      reload()
    })
  }
  return (
    <>
      <KeyList
        data={data}
        onConnect={() => setNaming(true)}
        onEnd={(k) => void tried(() => deviceKeysEnd({ app: app.id, id: k.id }).finally(reload))}
      />
      {naming && <NameDialog app={app.title} phones={data.phones} onClose={() => setNaming(false)} onName={make} />}
      {made && <ReadyDialog made={made} data={data} onClose={() => setMade(undefined)} />}
    </>
  )
}
