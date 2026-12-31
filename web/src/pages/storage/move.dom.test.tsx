import { afterEach, expect, test } from "bun:test"
import type { BucketMove, BucketMovePlan, StorageOldFiles } from "../../api/api.gen"
import { until } from "../../testing/dom"
import { bucket, cloud, GB, home, move, moved, NOW, offerOf, plan, world, type World } from "../../testing/storage"
import { at, closeStorage, dialog, offered, openStorage, press, said, shows } from "../../testing/storage-page"

afterEach(closeStorage)

const HERE = "/storage/bucket/karakeep-files"
const POST = `POST /buckets/karakeep-files/move`
const planned = (more: Partial<BucketMovePlan> = {}) => move({ step: "planned", plan: plan(more) })
const going = (more: Partial<BucketMove>): World => world({ buckets: [bucket({ move: move(more) })] })
const after = (more: Partial<BucketMove> = {}, b: Parameters<typeof bucket>[0] = {}): World =>
  world({ buckets: [bucket({ kind: "outside", storage: "sto_cloud", storageName: "Cloud", ...b, move: moved(more) })] })

for (const narrow of [false, true])
  test(`a move from the choice over the plan to the start, ${narrow ? "narrow" : "wide"}`, async () => {
    const w = world()
    const net = await openStorage(HERE, w, { narrow })
    await press("Move to another storage")
    await shows("Where should these files go?")
    expect(said()).toContain("38 GB, now in Home storage.")
    w.looks = [move({ step: "look", look: "names" }), planned({ older: -1, tags: true })]
    await press("Look what it takes")
    await until(() => document.querySelector("[aria-current=step]"), "the steps")
    await shows("Move to Cloud?")
    expect(net.to(`${POST}/look`)).toEqual([{ to: "sto_cloud" }])
    expect(net.to(`${POST}/start`)).toEqual([])
    expect(said()).toContain("41,208 files, together 38 GB")
    expect(said()).toContain("about 2 hours")
    expect(said()).toContain("After this these files are no longer in your backup")
    expect(said()).toContain("Old versions of files. Only the newest ones move.")
    expect(said()).toContain("Labels on files. Cloud keeps none.")
    w.looks = []
    await press("Start the move")
    await shows("Copying to Cloud")
    expect(net.to(`${POST}/start`)).toEqual([{ move: "mov_1" }])
    expect(at()).toBe(HERE)
  })

test("a storage that cannot take the files is there with its reason, and none at all leads to adding one", async () => {
  const other = cloud({ id: "sto_2", name: "Old NAS" })
  await openStorage(
    `${HERE}/move?to=sto_2`,
    world({ detail: { canMoveTo: [offerOf(cloud()), offerOf(other, { why: "conditions" })] } }),
  )
  await shows("Does not keep two writers apart")
  const radios = [...document.querySelectorAll("[role=radio]")]
  expect(radios.map((r) => [r.getAttribute("aria-checked"), r.hasAttribute("disabled")])).toEqual([
    ["true", false],
    ["false", true],
  ])
  await closeStorage()
  await openStorage(`${HERE}/move`, world({ storages: [home()] }))
  await shows("There is no other storage yet")
  await press("Add a storage")
  await until(() => at() === "/storage/add", "the ways")
})

const NO: [NonNullable<BucketMovePlan["no"]>, string, Partial<BucketMovePlan>?][] = [
  [
    "names",
    "a/b is a file, and there is a folder of the same name",
    { bad: [{ name: "a/b", why: "folder" }], badCount: 4 },
  ],
  ["room", "There is too little room in Cloud", { free: GB, needs: 3 * GB }],
  ["locked", "These files are locked"],
  ["cold", "x.jpg lies in cold storage", { bad: [{ name: "x.jpg", why: "cold" }], badCount: 1 }],
  ["conditions", "Cloud cannot keep two writers apart"],
  ["not-empty", "The bucket at Cloud is not empty"],
  ["test", "Cloud did not pass the test"],
]
for (const [no, text, more] of NO)
  test(`a plan with ${no} does not start and changes nothing`, async () => {
    const net = await openStorage(`${HERE}/move`, world({ looks: [planned({ no, ...more })] }))
    await shows(text)
    expect(said()).toContain("Nothing was changed.")
    expect(offered("Start the move")).toBe(false)
    expect(offered("Look again")).toBe(no !== "conditions")
    if (no === "names") expect(said()).toContain("And 3 more")
    if (no === "room") expect(said()).toContain("Missing2.0 GB")
    await press("Back to the bucket")
    await until(() => at() === HERE, "the bucket")
    expect(net.sent.map((s) => s.path)).toEqual(["/buckets/karakeep-files/move/stop"])
  })

test("a look can be left", async () => {
  const net = await openStorage(`${HERE}/move`, world({ looks: [move({ step: "look", look: "count" })] }))
  await shows("Looking what the move takes")
  expect(document.querySelector("[aria-current=step]")?.textContent).toContain("Count the files")
  await press("Cancel")
  await until(() => at() === HERE, "the bucket")
  expect(net.to(`${POST}/stop`)).toHaveLength(1)
})

test("a bucket whose app is gone cannot move", async () => {
  await openStorage(`${HERE}/move`, world({ buckets: [bucket({ gone: NOW - 900 })] }))
  await shows("These files cannot move now")
})

const STEPS: [string, Partial<BucketMove>, string[], boolean][] = [
  [
    "copy",
    { doneBytes: 19 * GB, doneFiles: 20_000, left: 3_600 },
    ["Copying to Cloud", "20,000 of 41,208 files, about 60 minutes left", "19 GB copied so far"],
    true,
  ],
  [
    "compare",
    { step: "compare", doneFiles: 100, again: 3 },
    ["Comparing both sides", "100 of 41,208 files compared.", "3 changed meanwhile"],
    true,
  ],
  ["wait", { step: "wait" }, ["Waiting for a quiet moment", "38 GB, all copied"], true],
  ["switch", { step: "switch" }, ["Switching now", "For up to 20 seconds Karakeep waits"], false],
  ["paused", { paused: true }, ["The move is paused", "costs money meanwhile"], true],
]
for (const [name, more, texts, stops] of STEPS)
  test(`a move shows its step: ${name}`, async () => {
    await openStorage(HERE, going(more))
    for (const text of texts) await shows(text)
    expect(said()).toContain("Karakeep works here now")
    expect(offered("Stop the move")).toBe(stops)
    expect(offered("Move to another storage")).toBe(false)
  })

test("a move pauses and goes on", async () => {
  const net = await openStorage(HERE, going({}))
  await press("Pause")
  await shows("The move is paused")
  await press("Go on")
  await shows("Copying to Cloud")
  expect(net.to(`${POST}/pause`)).toEqual([{ paused: true }, { paused: false }])
})

test("a stop asks first, says what stays, and the page says it ended", async () => {
  const net = await openStorage(HERE, going({ doneBytes: GB }))
  await press("Stop the move")
  await shows("Everything stays as it was. Karakeep keeps working with Home storage.")
  await press("Go on moving")
  await until(() => !dialog(), "the page")
  expect(net.sent).toEqual([])
  await press("Stop the move")
  await press("Stop it")
  await shows("The move was stopped")
  expect(said()).toContain("All files are in Home storage, as before. What the move copied is deleted.")
  expect(net.to(`${POST}/stop`)).toHaveLength(1)
})

for (const code of ["away", "refused", "full", "room", "names", "not-trusted", "test", "other"] as const)
  test(`a move that stands still by ${code} says so and that the app works`, async () => {
    const net = await openStorage(HERE, going({ code, side: "to", since: NOW - 600 }))
    await shows("The move stands still")
    expect(said()).toContain("Karakeep works as before with Home storage, and no file is lost.")
    expect(said()).not.toContain("storage.still")
    await press("Go on")
    await until(() => net.to(`${POST}/pause`).length === 1, "it goes on")
    expect(net.to(`${POST}/pause`)).toEqual([{ paused: false }])
  })

test("an app that is never quiet: the owner may switch now, after a question", async () => {
  const net = await openStorage(
    HERE,
    going({ step: "wait", canNow: true, busy: { bytes: 4 * GB, since: NOW - 3_600, uploads: 1, writes: 1 } }),
  )
  await shows("Copied, but Karakeep is never quiet")
  expect(said()).toContain("One upload of 4.0 GB has been running since")
  await press("Switch now")
  await shows("Uploads that are not finished begin anew.")
  expect(net.sent).toEqual([])
  await press("Switch now")
  await shows("Switching now")
  expect(net.to(`${POST}/now`)).toHaveLength(1)
})

test("after a move the way back says what it copies", async () => {
  const net = await openStorage(HERE, after())
  await shows("Moved to Cloud")
  expect(said()).toContain("Karakeep had to wait 4 seconds")
  expect(said()).toContain("These files are no longer in your backup.")
  await press("Go back to Home storage")
  await shows("Only what changed since the move is copied: 31 new files, 12 changed, 5 deleted.")
  await press("Go back")
  await shows("Going back to Home storage")
  expect(net.to(`${POST}/back`)).toEqual([{}])
  await press("Stop, stay in Cloud")
  await shows("You can go back later")
})

test("the way back into a given bucket says that files of others go there", async () => {
  const text = "Files that others put there are deleted."
  const from = { ...moved().from, given: true }
  const net = await openStorage(HERE, after({ from }))
  await press("Go back to Home storage")
  await shows(text)
  expect(net.sent).toEqual([])
  await closeStorage()
  await openStorage(HERE, after())
  await press("Go back to Home storage")
  await shows("Only what changed since the move is copied")
  expect(said()).not.toContain(text)
})

test("deleting what is in a given bucket says that everything there goes", async () => {
  const text = "Everything in the bucket in Cloud is deleted, also files that are not from this app."
  const net = await openStorage(`${HERE}/old?move=mov_1`, world({ page: { old: [old({ given: true })] } }))
  await press("Delete the old files")
  await shows(text)
  await closeStorage()
  const side = { from: { ...moved().to, given: true }, to: moved().from }
  const over = { step: "over", back: true, oldFiles: true, uses: "to", ...side } as const
  await openStorage(HERE, going(over))
  await shows("Deleting it empties the whole bucket there, also of files that are not from this app.")
  await closeStorage()
  await openStorage(HERE, going({ ...over, lossy: true }))
  await press("Delete the files in Cloud")
  await shows(text)
  await closeStorage()
  await openStorage(`${HERE}/old?move=mov_1`, world({ page: { old: [old()] } }))
  await press("Delete the old files")
  await shows("The files in the other storage are then the only ones.")
  expect(said()).not.toContain(text)
  expect(net.sent).toEqual([])
})

test("a stopped move whose list was lost says that its copies stay", async () => {
  await openStorage(HERE, going({ step: "ended", code: "not-trusted", side: "to" }))
  await shows("Popcan lost the list of what it copied to Cloud")
  expect(offered("Move to another storage")).toBe(true)
  await closeStorage()
  await openStorage(HERE, going({ step: "ended" }))
  await shows("Move to another storage")
  expect(said()).not.toContain("The move was stopped")
})

test("a file in the way is named", async () => {
  await openStorage(HERE, going({ code: "not-trusted", side: "to", file: "a/holiday.jpg" }))
  await shows("a/holiday.jpg is in Cloud, and Popcan does not know whose it is.")
  expect(offered("Go on")).toBe(true)
})

test("without room on the old side there is no way back", async () => {
  const w = after()
  w.back = { ...w.back, room: false, bytes: 9 * GB, free: GB }
  const net = await openStorage(HERE, w)
  await press("Go back to Home storage")
  await shows("There is too little room in Home storage")
  expect(offered("Go back")).toBe(false)
  expect(net.sent).toEqual([])
})

test("when the new side is dead the app can go back without its newest files", async () => {
  const dead = { dead: true, given: false, kind: "outside", name: "Cloud", storage: "sto_cloud" } as const
  const w = after({ to: dead }, { state: "away" })
  w.back = { ...w.back, dead: true, new: 2, changed: 1 }
  const net = await openStorage(HERE, w)
  await shows("Cloud does not answer")
  expect(said()).toContain("The old files are still whole in Home storage.")
  expect(said()).toContain("The files cannot be shown now")
  await press("Go back without it")
  await shows("2 files from after the move will be missing, and 1 will be as it was before it.")
  expect(offered("Download the list")).toBe(true)
  await press("Go back anyway")
  await until(() => net.to(`${POST}/back`).length === 1, "the way back")
  expect(net.to(`${POST}/back`)).toEqual([{ lossy: true }])
})

test("back again: the copy at the provider goes when the owner says so", async () => {
  const w = going({ step: "over", back: true, oldFiles: true, uses: "to", from: moved().to, to: moved().from })
  const net = await openStorage(HERE, w)
  await shows("Back in Home storage")
  await press("Delete the copy in Cloud")
  await until(() => net.to(`${POST}/clean`).length === 1, "the clean up")
  expect(net.to(`${POST}/clean`)).toEqual([{ move: "mov_1", remove: true }])
})

test("back without the newest files: they are named, and go only after a question", async () => {
  const side = { from: moved().to, to: moved().from }
  const w = going({ step: "over", back: true, lossy: true, oldFiles: true, uses: "to", ...side })
  const net = await openStorage(HERE, w)
  await shows("Back in Home storage, without the newest files")
  expect(said()).toContain("What it saved or changed after the move is only in Cloud.")
  expect(said()).not.toContain("Nothing is lost")
  await press("Delete the files in Cloud")
  await shows("Delete the newest files too?")
  expect(net.sent).toEqual([])
  await press("Delete for good")
  await until(() => net.to(`${POST}/clean`).length === 1, "the clean up")
})

test("old files with the newest ones among them say so before they are deleted", async () => {
  const net = await openStorage(`${HERE}/old?move=mov_1`, world({ page: { old: [old({ lossy: true })] } }))
  await shows("The newest files are only here")
  await press("Delete the old files")
  await shows("What was saved or changed after the move is only in Cloud.")
  expect(said()).not.toContain("The files in the other storage are then the only ones.")
  expect(net.sent).toEqual([])
  await closeStorage()
  await openStorage("/storage", world({ page: { old: [old({ lossy: true })] } }))
  await shows("with the newest files, which are only here")
})

test("old files that are being deleted are said", async () => {
  await openStorage(HERE, going({ step: "over", oldRemoves: true }))
  await shows("The old files are being deleted")
})

const old = (more: Partial<StorageOldFiles> = {}): StorageOldFiles => ({
  bucket: "karakeep-files",
  bytes: 3 * GB,
  files: 9,
  given: false,
  kept: false,
  lossy: false,
  move: "mov_1",
  since: NOW - 900_000,
  storage: "sto_cloud",
  storageName: "Cloud",
  until: 0,
  ...more,
})

test("old files are kept, or deleted after a question", async () => {
  const w = world({ page: { old: [old()] } })
  const net = await openStorage(`${HERE}/old?move=mov_1`, w)
  await shows("no longer possible")
  expect(said()).toContain("money at Cloud")
  await press("Delete the old files")
  await shows("The files in the other storage are then the only ones.")
  expect(net.sent).toEqual([])
  await press("Delete 3.0 GB")
  await until(() => at() === "/storage", "the page")
  expect(net.to(`${POST}/clean`)).toEqual([{ move: "mov_1", remove: true }])
  await closeStorage()
  const kept = await openStorage(`${HERE}/old`, world({ page: { old: [old()] } }))
  await press("Keep them")
  await until(() => at() === "/storage", "the page")
  expect(kept.to(`${POST}/clean`)).toEqual([{ move: "mov_1", remove: false }])
  await closeStorage()
  await openStorage(`${HERE}/old`, world({ buckets: [] }))
  await shows("No old files are here")
})

test("a bucket says who may use it, and that nothing is open", async () => {
  const net = await openStorage(`${HERE}/access`, world({ detail: { askedOpen: true } }))
  await shows("Everyone else")
  expect(said()).toContain("Reads and writes.")
  expect(said()).toContain("Karakeep asked for files everybody can read")
  expect(net.sent).toEqual([])
})

test("the backup of a bucket ends only after a question", async () => {
  const net = await openStorage(`${HERE}/settings`, world())
  await press("Backup")
  await shows("Stop backing up karakeep-files?")
  expect(net.sent).toEqual([])
  await press("Stop backing up")
  await shows("These files are in no backup.")
  await press("Backup")
  await until(() => net.sent.length === 2, "the switch")
  expect(net.to("PATCH /buckets/karakeep-files")).toEqual([{ backup: false }, { backup: true }])
})

test("only a bucket without an app is deleted, after a question", async () => {
  const net = await openStorage(`${HERE}/settings`, world())
  await shows("Not possible while Karakeep uses it")
  await closeStorage()
  const gone = await openStorage(HERE, world({ buckets: [bucket({ gone: NOW - 900 })] }))
  await shows("No app uses these files")
  await press("Delete the bucket")
  await shows("Delete karakeep-files?")
  expect(said()).toContain("Their copies in your backups are deleted too")
  await press("Delete for good")
  await until(() => at() === "/storage", "the page")
  expect(net.sent).toEqual([])
  expect(gone.sent.map((s) => `${s.method} ${s.path}`)).toEqual(["DELETE /buckets/karakeep-files"])
})

const STATES: [Parameters<typeof bucket>[0], string, string][] = [
  [{ state: "away" }, "Karakeep cannot read or save files until it is back.", "The files cannot be shown now"],
  [{ state: "no-writes" }, "Karakeep can read and delete, but not save.", "Nothing here yet"],
  [{ state: "gone" }, "The files of this bucket are gone", "Closed"],
  [{ state: "making" }, "This bucket is being made", "Closed"],
  [{ warning: "same-disk" }, "If the disk breaks, both are gone.", "Nothing here yet"],
]
for (const [more, text, files] of STATES)
  test(`a bucket says its state: ${more?.state ?? more?.warning}`, async () => {
    await openStorage(HERE, world({ buckets: [bucket(more)] }))
    await shows(text)
    await shows(files)
  })

test("after an old backup the owner says which files count", async () => {
  const net = await openStorage(HERE, world({ buckets: [bucket({ state: "waits" })] }))
  await shows("Which files count?")
  await press("In Home storage, as in the backup")
  await shows("What it saved after the move is not in it.")
  expect(net.sent).toEqual([])
  await press("Use this place")
  await until(() => net.sent.length === 1, "the answer")
  expect(net.to("PATCH /buckets/karakeep-files")).toEqual([{ side: "old" }])
})

test("a bucket and a part that are not there", async () => {
  await openStorage("/storage/bucket/nothing", world())
  await shows("This bucket is not here")
})
