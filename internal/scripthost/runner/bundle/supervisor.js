// @bun
// src/main.ts
import { tmpdir } from "os";
import { join as join2 } from "path";

// src/frames.ts
var OPEN = 0, DATA = 1, CLOSE = 2;
var MAX_DATA = 1048576;
function encode(session, type, data = new Uint8Array) {
  let out = new Uint8Array(9 + data.length), view = new DataView(out.buffer);
  return view.setUint32(0, session), view.setUint8(4, type), view.setUint32(5, data.length), out.set(data, 9), out;
}

class Decoder {
  #rest = new Uint8Array;
  push(chunk) {
    let buf = new Uint8Array(this.#rest.length + chunk.length);
    buf.set(this.#rest), buf.set(chunk, this.#rest.length);
    let view = new DataView(buf.buffer), out = [], at = 0;
    while (buf.length - at >= 9) {
      let size = view.getUint32(at + 5);
      if (size > 1048576)
        throw Error("frame too large");
      if (buf.length - at < 9 + size)
        break;
      let data = buf.slice(at + 9, at + 9 + size);
      out.push({ session: view.getUint32(at), type: view.getUint8(at + 4), data }), at += 9 + size;
    }
    return this.#rest = buf.slice(at), out;
  }
}

// src/supervisor.ts
import { mkdtempSync, realpathSync, rmSync } from "fs";
import { join } from "path";
var ENV = { BUN_JSC_useTailCalls: "0", DO_NOT_TRACK: "1", PATH: "" };

class Supervisor {
  #o;
  #sessions = /* @__PURE__ */ new Map;
  #timer;
  constructor(o) {
    this.#o = o, this.#timer = setInterval(() => void this.#weigh(), o.everyMs);
  }
  get size() {
    return this.#sessions.size;
  }
  stop() {
    clearInterval(this.#timer);
    for (let id of this.#sessions.keys())
      this.#kill(id);
  }
  async handle({ session, type, data }) {
    if (type === OPEN)
      await this.#open(session, (/* @__PURE__ */ new TextDecoder()).decode(data));
    else if (type === CLOSE)
      this.#kill(session);
    else if (type === DATA) {
      let stdin = this.#sessions.get(session)?.child.stdin;
      if (!stdin)
        return;
      try {
        stdin.write(data), await stdin.flush();
      } catch {
        this.#kill(session);
      }
    }
  }
  async#open(id, timeZone) {
    if (this.#sessions.has(id))
      return;
    if (this.#sessions.size >= this.#o.maxSessions) {
      await this.#end(id, "busy");
      return;
    }
    let dir = realpathSync(mkdtempSync(join(this.#o.dir, "run-"))), tz = /^[A-Za-z0-9_+/-]{0,64}$/.test(timeZone) ? timeZone : "", s = { child: Bun.spawn(this.#o.command, {
      cwd: dir,
      env: { ...ENV, TMPDIR: dir, TZ: tz },
      stdin: "pipe",
      stdout: "pipe",
      stderr: "ignore"
    }), dir, reason: "done" };
    this.#sessions.set(id, s), this.#relay(id, s);
  }
  async#relay(id, s) {
    try {
      for await (let chunk of s.child.stdout)
        for (let at = 0;at < chunk.length; at += MAX_DATA)
          await this.#o.send(encode(id, DATA, chunk.subarray(at, at + MAX_DATA)));
    } catch {
      s.reason = "crash";
    }
    if (await s.child.exited !== 0 && s.reason === "done")
      s.reason = "crash";
    this.#sessions.delete(id), rmSync(s.dir, { recursive: !0, force: !0 }), await this.#end(id, s.reason);
  }
  #end(id, reason) {
    return this.#o.send(encode(id, CLOSE, (/* @__PURE__ */ new TextEncoder()).encode(reason)));
  }
  #kill(id) {
    this.#sessions.get(id)?.child.kill("SIGKILL");
  }
  async#weigh() {
    for (let s of this.#sessions.values()) {
      if (await this.#o.residentBytes(s.child.pid).catch(() => 0) <= this.#o.maxBytes)
        continue;
      s.reason = "memory", s.child.kill("SIGKILL");
    }
  }
}
async function residentBytes(pid) {
  if (process.platform === "linux") {
    let status = await Bun.file(`/proc/${pid}/status`).text();
    return Number(/^VmRSS:\s+(\d+) kB$/m.exec(status)?.[1] ?? 0) * 1024;
  }
  let ps = Bun.spawnSync(["/bin/ps", "-o", "rss=", "-p", String(pid)]);
  return Number(ps.stdout.toString().trim() || 0) * 1024;
}

// src/main.ts
var MAX_SESSIONS = 32, MAX_BYTES = 536870912, CHECK_EVERY_MS = 50, out = Bun.stdout.writer(), last = Promise.resolve();
function send(frame) {
  return last = last.then(async () => {
    out.write(frame), await out.flush();
  }), last;
}
var supervisor = new Supervisor({
  command: [process.execPath, "--smol", process.argv[2] ?? join2(import.meta.dir, "runner.js")],
  dir: tmpdir(),
  maxSessions: MAX_SESSIONS,
  maxBytes: MAX_BYTES,
  everyMs: CHECK_EVERY_MS,
  residentBytes,
  send
}), decoder = new Decoder;
for await (let chunk of Bun.stdin.stream())
  for (let frame of decoder.push(chunk))
    supervisor.handle(frame);
supervisor.stop();
process.exit(0);
