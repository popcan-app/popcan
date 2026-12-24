// @bun
// src/main.ts
import { tmpdir } from "os";
import { dirname, join as join2 } from "path";

// src/frames.ts
var OPEN = 0, DATA = 1, CLOSE = 2, BUNDLE = 3;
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

// src/landlock.ts
import { closeSync, constants, openSync, statSync } from "fs";

// src/libc.ts
import { dlopen, ptr } from "bun:ffi";
var args = ["i64", "i64", "i64", "i64", "i64"], CALLS = {
  syscall: { args, returns: "i64" },
  prctl: { args, returns: "i32" }
}, LIMITS = {
  getrlimit: { args: ["i32", "ptr"], returns: "i32" },
  setrlimit: { args: ["i32", "ptr"], returns: "i32" }
}, RLIMIT_STACK = 3, STACK_BYTES = 8n << 20n, NAMES = [`libc.musl-${process.arch === "arm64" ? "aarch64" : "x86_64"}.so.1`, "libc.so.6"];
function first(open) {
  let last;
  for (let name of NAMES)
    try {
      return open(name);
    } catch (e) {
      last = e;
    }
  throw last;
}
var libc = () => first((name) => dlopen(name, CALLS).symbols), address = (memory) => BigInt(ptr(memory));
function limitStack() {
  let c = first((name) => dlopen(name, LIMITS).symbols), limit = new BigUint64Array(2);
  if (c.getrlimit(RLIMIT_STACK, limit) !== 0)
    throw Error("the stack limit cannot be read");
  if ((limit[0] ?? 0n) <= STACK_BYTES)
    return;
  if (limit[0] = STACK_BYTES, c.setrlimit(RLIMIT_STACK, limit) !== 0)
    throw Error("the stack limit cannot be set");
}

// src/landlock.ts
var CREATE_RULESET = 444n, ADD_RULE = 445n, RESTRICT_SELF = 446n, CREATE_RULESET_VERSION = 1n, RULE_PATH_BENEATH = 1n, O_PATH = 2097152, PR_SET_NO_NEW_PRIVS = 38n, EXECUTE = 1n << 0n, WRITE_FILE = 1n << 1n, READ_FILE = 1n << 2n, READ_DIR = 1n << 3n, FIRST_ABI = (1n << 13n) - 1n, REFER = 1n << 13n, TRUNCATE = 1n << 14n, IOCTL_DEV = 1n << 15n, FILE_ONLY = EXECUTE | WRITE_FILE | READ_FILE | TRUNCATE | IOCTL_DEV, ALL_TCP = 3n, ALL_SCOPES = 3n, SIGNALS_ABI = 6;
function landlockAbi() {
  if (process.platform !== "linux")
    return 0;
  try {
    return Math.max(Number(libc().syscall(CREATE_RULESET, 0n, 0n, CREATE_RULESET_VERSION, 0n)), 0);
  } catch {
    return 0;
  }
}
function handled(abi) {
  return FIRST_ABI | (abi >= 2 ? REFER : 0n) | (abi >= 3 ? TRUNCATE : 0n) | (abi >= 5 ? IOCTL_DEV : 0n);
}
function confine(paths) {
  let abi = landlockAbi();
  if (abi < 1)
    throw Error("landlock is not available");
  let c = libc(), all = handled(abi), allowed = {
    own: all & ~EXECUTE,
    read: READ_FILE | READ_DIR,
    run: READ_FILE | READ_DIR | EXECUTE
  }, rules = new BigUint64Array([all, abi >= 4 ? ALL_TCP : 0n, abi >= SIGNALS_ABI ? ALL_SCOPES : 0n]), size = abi >= SIGNALS_ABI ? 24n : abi >= 4 ? 16n : 8n, ruleset = c.syscall(CREATE_RULESET, address(rules), size, 0n, 0n);
  if (ruleset < 0n)
    throw Error("landlock refused the rule set");
  for (let [path, access] of Object.entries(paths)) {
    let stat = statSync(path, { throwIfNoEntry: !1 });
    if (!stat)
      continue;
    let fd = openSync(path, constants.O_RDONLY | O_PATH), rule = new DataView(new ArrayBuffer(12));
    rule.setBigUint64(0, allowed[access] & (stat.isDirectory() ? all : FILE_ONLY & all), !0), rule.setInt32(8, fd, !0);
    let added = c.syscall(ADD_RULE, ruleset, RULE_PATH_BENEATH, address(rule), 0n);
    if (closeSync(fd), added !== 0n)
      throw Error("landlock refused a rule");
  }
  if (c.prctl(PR_SET_NO_NEW_PRIVS, 1n, 0n, 0n, 0n) !== 0)
    throw Error("no_new_privs was refused");
  if (c.syscall(RESTRICT_SELF, ruleset, 0n, 0n, 0n) !== 0n)
    throw Error("landlock refused to restrict the process");
}

// src/memory.ts
import { readdirSync, readFileSync } from "fs";
var DEPTH = 64;
function parseStatus(text) {
  let rows = new Map(text.split(`
`).map((row) => [row.split(":", 1)[0], row])), field = (name) => Number(/^\w+:\s+(\d+)/.exec(rows.get(name) ?? "")?.[1] ?? 0), zombie = /^State:\s+Z/.test(rows.get("State") ?? "");
  return { parent: field("PPid"), bytes: field("VmRSS") * 1024, zombie };
}
function status(pid) {
  try {
    return parseStatus(readFileSync(`/proc/${pid}/status`, "utf8"));
  } catch {
    return;
  }
}
function measureProcesses(pids) {
  if (process.platform === "linux")
    return { bytes: new Map(pids.map((pid) => [pid, status(pid)?.bytes ?? 0])), strays: 0 };
  if (pids.length === 0)
    return { bytes: /* @__PURE__ */ new Map, strays: 0 };
  let rows = Bun.spawnSync(["/bin/ps", "-o", "pid=,rss=", "-p", pids.join(",")]).stdout.toString().trim().split(`
`);
  return { bytes: new Map(rows.map((row) => {
    let [pid = 0, kib = 0] = row.trim().split(/\s+/).map(Number);
    return [pid, kib * 1024];
  })), strays: 0 };
}
function measureContainer(pids) {
  let all = /* @__PURE__ */ new Map;
  for (let name of readdirSync("/proc")) {
    let s = /^\d+$/.test(name) ? status(Number(name)) : void 0;
    if (s)
      all.set(Number(name), s);
  }
  let { out, orphans, strays } = attribute(all, new Set(pids), /* @__PURE__ */ new Set([1, process.pid]));
  for (let pid of orphans)
    try {
      process.kill(pid, "SIGKILL");
    } catch {
      continue;
    }
  return { bytes: out, strays };
}
function attribute(all, sessions, roots) {
  let out = new Map([...sessions].map((pid) => [pid, 0])), orphans = [], strays = 0;
  for (let [pid, { bytes, zombie }] of all) {
    if (roots.has(pid))
      continue;
    let at = pid;
    for (let i = 0;i < DEPTH && !sessions.has(at); i++)
      at = all.get(at)?.parent ?? 0;
    if (sessions.has(at))
      out.set(at, (out.get(at) ?? 0) + bytes);
    else if (orphans.push(pid), !zombie)
      strays++;
  }
  return { out, orphans, strays };
}

// src/seccomp.ts
var CALLS2 = {
  x64: {
    arch: 3221225534,
    limits: 302,
    closed: {
      shmget: 29,
      semget: 64,
      msgget: 68,
      setpriority: 141,
      sched_setparam: 142,
      sched_setscheduler: 144,
      sched_setaffinity: 203,
      mq_open: 240,
      ioprio_set: 251,
      inotify_add_watch: 254,
      sched_setattr: 314
    }
  },
  arm64: {
    arch: 3221225655,
    limits: 261,
    closed: {
      inotify_add_watch: 27,
      ioprio_set: 30,
      sched_setparam: 118,
      sched_setscheduler: 119,
      sched_setaffinity: 122,
      setpriority: 140,
      mq_open: 180,
      msgget: 186,
      semget: 190,
      shmget: 194,
      sched_setattr: 274
    }
  }
}, LOAD = 32, EQUAL = 21, AT_LEAST = 53, RETURN = 6, ALLOW = 2147418112, REFUSE = 327681, X32 = 1073741824, CALL_OFFSET = 0, ARCH_OFFSET = 4, PROCESS_OFFSET = 16, PR_SET_SECCOMP = 22n, MODE_FILTER = 2n, PR_SET_NO_NEW_PRIVS2 = 38n;
function filter(arch) {
  let { arch: id, limits, closed } = CALLS2[arch], numbers = Object.values(closed), refuse = numbers.length + 8, steps = [
    [LOAD, 0, 0, ARCH_OFFSET],
    [EQUAL, 0, refuse - 2, id],
    [LOAD, 0, 0, CALL_OFFSET],
    [AT_LEAST, refuse - 4, 0, X32],
    ...numbers.map((n, i) => [EQUAL, refuse - 5 - i, 0, n]),
    [EQUAL, 0, 2, limits],
    [LOAD, 0, 0, PROCESS_OFFSET],
    [EQUAL, 0, 1, 0],
    [RETURN, 0, 0, ALLOW],
    [RETURN, 0, 0, REFUSE]
  ], out = new DataView(new ArrayBuffer(steps.length * 8));
  return steps.forEach(([code, yes, no, value], i) => {
    out.setUint16(i * 8, code, !0), out.setUint8(i * 8 + 2, yes), out.setUint8(i * 8 + 3, no), out.setUint32(i * 8 + 4, value, !0);
  }), out;
}
function closeCalls() {
  let { arch } = process;
  if (arch !== "x64" && arch !== "arm64")
    return !1;
  let steps = filter(arch), program = new DataView(new ArrayBuffer(16));
  program.setUint16(0, steps.byteLength / 8, !0), program.setBigUint64(8, address(steps), !0);
  let c = libc();
  if (c.prctl(PR_SET_NO_NEW_PRIVS2, 1n, 0n, 0n, 0n) !== 0)
    throw Error("no_new_privs was refused");
  return c.prctl(PR_SET_SECCOMP, MODE_FILTER, address(program), 0n, 0n) === 0;
}

// src/supervisor.ts
import { chmodSync, mkdtempSync, readdirSync as readdirSync2, realpathSync, rmSync } from "fs";
import { join } from "path";
var MAX_UNREAD = 34603008, FRAME_COST = 1024, QUIET_LOOKS = 20, ENV = { BUN_JSC_useTailCalls: "0", DO_NOT_TRACK: "1", PATH: "" };

class Supervisor {
  #o;
  #sessions = /* @__PURE__ */ new Map;
  #timer;
  #quiet = 0;
  constructor(o) {
    this.#o = o;
  }
  get size() {
    return this.#sessions.size;
  }
  stop() {
    this.#rest();
    for (let s of this.#sessions.values())
      kill(s.child.pid), remove(s.dir);
  }
  async handle({ session, type, data }) {
    if (type === OPEN)
      await this.#open(session, (/* @__PURE__ */ new TextDecoder()).decode(data), this.#o.command);
    else if (type === BUNDLE)
      await this.#open(session, "", this.#o.bundle);
    else if (type === CLOSE)
      this.#kill(session);
    else if (type === DATA) {
      let s = this.#sessions.get(session);
      if (s)
        await this.#feed(s, data);
    }
  }
  async#feed(s, data) {
    let size = data.length + FRAME_COST;
    if (s.unread + size > MAX_UNREAD) {
      s.reason = "memory", kill(s.child.pid);
      return;
    }
    s.unread += size;
    try {
      s.child.stdin.write(data), await s.child.stdin.flush(), s.unread -= size;
    } catch {
      kill(s.child.pid);
    }
  }
  async#open(id, timeZone, command) {
    if (this.#sessions.has(id))
      return;
    if (this.#sessions.size >= this.#o.maxSessions) {
      await this.#end(id, "busy");
      return;
    }
    let s;
    try {
      s = this.#spawn(timeZone, command);
    } catch {
      await this.#end(id, "failed");
      return;
    }
    this.#sessions.set(id, s), this.#quiet = 0, this.#timer ??= setInterval(() => this.#weigh(), this.#o.everyMs), this.#relay(id, s);
  }
  #spawn(timeZone, command) {
    let dir = realpathSync(mkdtempSync(join(this.#o.dir, "run-"))), tz = /^[A-Za-z0-9_+/-]{0,64}$/.test(timeZone) ? timeZone : "";
    try {
      return { child: Bun.spawn(command, {
        cwd: dir,
        env: { ...ENV, TMPDIR: dir, TZ: tz },
        stdin: "pipe",
        stdout: "pipe",
        stderr: "ignore",
        detached: !0
      }), dir, unread: 0, reason: "done" };
    } catch (e) {
      throw remove(dir), e;
    }
  }
  async#relay(id, s) {
    let ended = s.child.exited.finally(() => kill(s.child.pid));
    try {
      for await (let chunk of s.child.stdout)
        for (let at = 0;at < chunk.length; at += MAX_DATA)
          await this.#o.send(encode(id, DATA, chunk.subarray(at, at + MAX_DATA)));
    } catch {
      s.reason = "crash", kill(s.child.pid);
    }
    if (await ended !== 0 && s.reason === "done")
      s.reason = "crash";
    this.#sessions.delete(id), remove(s.dir), await this.#end(id, s.reason);
  }
  async#end(id, reason) {
    await this.#o.send(encode(id, CLOSE, (/* @__PURE__ */ new TextEncoder()).encode(reason))).catch(() => {});
  }
  #kill(id) {
    let s = this.#sessions.get(id);
    if (s)
      kill(s.child.pid);
  }
  #rest() {
    clearInterval(this.#timer), this.#timer = void 0;
  }
  #weigh() {
    let sessions = [...this.#sessions.values()], { bytes, strays } = this.#o.measure(sessions.map((s) => s.child.pid));
    if (this.#quiet = sessions.length === 0 && strays === 0 ? this.#quiet + 1 : 0, this.#quiet >= QUIET_LOOKS)
      this.#rest();
    for (let s of sessions) {
      if ((bytes.get(s.child.pid) ?? 0) <= this.#o.maxBytes)
        continue;
      s.reason = "memory", kill(s.child.pid);
    }
  }
}
function kill(pid) {
  try {
    process.kill(-pid, "SIGKILL");
  } catch {
    return;
  }
}
function remove(dir) {
  try {
    rmSync(dir, { recursive: !0, force: !0 });
  } catch {
    try {
      unlock(dir), rmSync(dir, { recursive: !0, force: !0 });
    } catch {
      return;
    }
  }
}
function unlock(dir) {
  chmodSync(dir, 448);
  for (let entry of readdirSync2(dir, { withFileTypes: !0 }))
    if (entry.isDirectory())
      unlock(join(dir, entry.name));
}

// src/main.ts
var MAX_SESSIONS = 32, MAX_BYTES = 536870912, CHECK_EVERY_MS = 50, RUNNER_FLAGS = ["--smol", "--no-macros", "--no-install", "--no-addons"], START = "--start", CONTAINER = "--container";
function start(program) {
  if (limitStack(), landlockAbi() > 0)
    confine({
      [process.cwd()]: "own",
      [process.execPath]: "run",
      [dirname(program)]: "read",
      "/lib": "run",
      "/lib64": "run",
      "/usr/lib": "run",
      "/proc/self": "read"
    });
  throw closeCalls(), process.execve?.(process.execPath, [process.execPath, ...RUNNER_FLAGS, program], process.env), Error("the session did not start");
}
function command(program) {
  if (process.platform === "linux")
    return [process.execPath, "--smol", import.meta.path, START, program];
  return [
    "/bin/sh",
    "-c",
    'ulimit -Ss 8176; exec /usr/bin/env -u PWD -u OLDPWD -u SHLVL -u _ "$0" "$@"',
    process.execPath,
    ...RUNNER_FLAGS,
    program
  ];
}
function warn() {
  let abi = landlockAbi();
  if (abi >= SIGNALS_ABI)
    return;
  console.error(`agents: this kernel cannot keep scripts apart by ${abi === 0 ? "files and signals" : "signals"} (Landlock ABI ${abi})`);
}
async function supervise(runner, container) {
  warn();
  let out = Bun.stdout.writer(), last = Promise.resolve(), supervisor = new Supervisor({
    command: command(runner),
    bundle: command(join2(dirname(import.meta.path), "bundler.js")),
    dir: tmpdir(),
    maxSessions: MAX_SESSIONS,
    maxBytes: MAX_BYTES,
    everyMs: CHECK_EVERY_MS,
    measure: container ? measureContainer : measureProcesses,
    send: (frame) => (last = last.then(async () => {
      out.write(frame), await out.flush();
    }), last)
  }), decoder = new Decoder, code = 0;
  try {
    for await (let chunk of Bun.stdin.stream())
      for (let frame of decoder.push(chunk))
        supervisor.handle(frame);
  } catch {
    code = 1;
  }
  supervisor.stop(), process.exit(code);
}
var args2 = process.argv.slice(2);
if (args2[0] === START)
  start(args2[1] ?? "");
var container = args2[0] === CONTAINER, runner = args2[container ? 1 : 0] ?? join2(dirname(import.meta.path), "runner.js");
await supervise(runner, container);
