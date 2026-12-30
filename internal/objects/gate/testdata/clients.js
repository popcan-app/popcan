import { randomBytes } from "node:crypto"
import { Readable } from "node:stream"
import {
  CopyObjectCommand,
  DeleteObjectsCommand,
  GetObjectCommand,
  HeadObjectCommand,
  ListObjectsV2Command,
  PutObjectCommand,
  S3Client,
} from "@aws-sdk/client-s3"
import { Upload } from "@aws-sdk/lib-storage"
import { getSignedUrl } from "@aws-sdk/s3-request-presigner"
import * as Minio from "minio"

const env = process.env
const s3 = new S3Client({ endpoint: env.S3_ENDPOINT, region: "us-east-1", forcePathStyle: true, maxAttempts: 1 })
const big = randomBytes(12 * 1024 * 1024 + 3)
let bad = 0

async function step(name, f) {
  try {
    await f()
    console.log("ok   js", name)
  } catch (e) {
    bad++
    console.log("FAIL js", name, e.name, e.message)
  }
}

function same(a, b) {
  if (!Buffer.from(a).equals(Buffer.from(b))) throw new Error("not the same")
}

const files = { Bucket: "files" }

async function get(key) {
  const out = await s3.send(new GetObjectCommand({ ...files, Key: key }))
  return out.Body.transformToByteArray()
}

await step("put, head, get", async () => {
  await s3.send(
    new PutObjectCommand({ ...files, Key: "js/ü a+b", Body: "text", ContentType: "a/b", Metadata: { who: "me" } }),
  )
  same(await get("js/ü a+b"), Buffer.from("text"))
  const h = await s3.send(new HeadObjectCommand({ ...files, Key: "js/ü a+b" }))
  if (h.Metadata.who !== "me" || h.ContentType !== "a/b") throw new Error("other headers")
})
await step("a stream", async () => {
  await s3.send(
    new PutObjectCommand({ ...files, Key: "js/stream", Body: Readable.from([big]), ContentLength: big.length }),
  )
  same(await get("js/stream"), big)
})
await step("a stream in parts", async () => {
  await new Upload({ client: s3, params: { ...files, Key: "js/parts", Body: Readable.from([big]) } }).done()
  same(await get("js/parts"), big)
})
await step("copy", async () => {
  await s3.send(new CopyObjectCommand({ Bucket: "other", Key: "js", CopySource: "files/js/%C3%BC%20a%2Bb" }))
})
await step("signed addresses", async () => {
  const to = await getSignedUrl(s3, new PutObjectCommand({ ...files, Key: "js/signed", ContentType: "x/y" }), {
    expiresIn: 60,
  })
  const put = await fetch(to, { method: "PUT", body: "signed", headers: { "content-type": "x/y" } })
  if (!put.ok) throw new Error(await put.text())
  const from = await getSignedUrl(
    s3,
    new GetObjectCommand({ ...files, Key: "js/signed", ResponseContentDisposition: "attachment" }),
    { expiresIn: 60 },
  )
  const got = await fetch(from)
  if ((await got.text()) !== "signed" || got.headers.get("content-disposition") !== "attachment")
    throw new Error("another answer")
})
await step("list and delete", async () => {
  const l = await s3.send(new ListObjectsV2Command({ ...files, Prefix: "js/" }))
  if (l.KeyCount !== 4) throw new Error(`${l.KeyCount} files`)
  const d = await s3.send(
    new DeleteObjectsCommand({ ...files, Delete: { Objects: l.Contents.map((o) => ({ Key: o.Key })) } }),
  )
  if (d.Deleted.length !== 4) throw new Error("not all")
})

const at = new URL(env.S3_ENDPOINT)
const mc = new Minio.Client({
  endPoint: at.hostname,
  port: Number(at.port),
  useSSL: false,
  accessKey: env.AWS_ACCESS_KEY_ID,
  secretKey: env.AWS_SECRET_ACCESS_KEY,
})
await step("minio: put, get, parts, list, sign, delete", async () => {
  if (!(await mc.bucketExists("files"))) throw new Error("no bucket")
  await mc.putObject("files", "mjs/a b", "text", undefined, { "Content-Type": "a/b", "X-Amz-Meta-Who": "me" })
  await mc.putObject("files", "mjs/big", Readable.from([big]))
  const read = async (key) => Buffer.concat(await (await mc.getObject("files", key)).toArray())
  same(await read("mjs/a b"), Buffer.from("text"))
  same(await read("mjs/big"), big)
  const put = await fetch(await mc.presignedPutObject("files", "mjs/signed", 60), { method: "PUT", body: "signed" })
  if (!put.ok) throw new Error(await put.text())
  const got = await fetch(await mc.presignedGetObject("files", "mjs/signed", 60))
  if ((await got.text()) !== "signed") throw new Error("another file")
  await mc.copyObject("files", "mjs/copy", "/files/mjs/big")
  const names = await mc
    .listObjectsV2("files", "mjs/", true)
    .map((o) => o.name)
    .toArray()
  if (names.length !== 4) throw new Error(names.join())
  await mc.removeObjects("files", names)
})

process.exit(bad)
