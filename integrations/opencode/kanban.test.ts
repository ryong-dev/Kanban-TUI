import { describe, expect, test } from "bun:test"
import { chmodSync, mkdtempSync, readFileSync, writeFileSync } from "fs"
import { tmpdir } from "os"
import { join } from "path"

import Kanban from "./kanban"

type Call = { args: readonly string[]; cwd: string; env?: Record<string, string>; timeoutMs?: number }

function harness(options: {
  project?: string
  list?: string
  getSession?: (parameters: any) => Promise<any>
  env?: Record<string, string>
  reconcileError?: Error
  count?: string
  syncError?: Error
  syncHangs?: boolean
  syncTimeoutMs?: number
} = {}) {
  const calls: Call[] = []
  const dependencies = {
    hooksDisabled: () => options.env?.KB_HOOKS_DISABLED === "1",
    reconciling: () => options.env?.KB_RECONCILING === "1",
    ...(options.syncTimeoutMs === undefined ? {} : { syncTimeoutMs: options.syncTimeoutMs }),
    runKb: async (args: readonly string[], cwd: string, timeoutMs?: number) => {
      const call: Call = { args, cwd, timeoutMs }
      calls.push(call)
      if (args[0] === "detect-project") return options.project ?? "kanban-tui"
      if (args[0] === "list") return options.list ?? "Aug 10  Fix adapter"
      if (args[0] === "sync") {
        if (options.syncError) throw options.syncError
        if (options.syncHangs) return new Promise<string | undefined>(() => {})
        return "new 0, updated 0, done 0, skipped 0"
      }
      if (args[0] === "count") {
        return options.count ?? JSON.stringify({
          active_features: 1,
          features: [{ id: "feat-a", title: "Feature A", project: "kanban-tui", done: 2, total: 5, active: "T3 Build it" }],
        })
      }
      if (args[0] === "reconcile") {
        if (options.reconcileError) throw options.reconcileError
        return "{\"schema_version\":1}"
      }
      return ""
    },
  }
  const context = {
    directory: "/repo",
    worktree: "/repo-worktree",
    client: {
      session: {
        get: options.getSession ?? (async ({ sessionID }: any) => ({ data: { id: sessionID } })),
      },
    },
  }
  return { calls, context, dependencies }
}

async function plugin(harness: ReturnType<typeof harness>) {
  return Kanban(harness.context as any, harness.dependencies as any)
}

async function created(hooks: any, id: string, parentID?: string) {
  await hooks.event({
    event: {
      type: "session.created",
      properties: { info: { id, parentID } },
    },
  })
}

describe("OpenCode kanban adapter", () => {
  test("disabled hooks do not invoke kb", async () => {
    const h = harness({ env: { KB_HOOKS_DISABLED: "1" } })
    const hooks = await plugin(h)

    expect(Object.keys(hooks)).toHaveLength(0)
    expect(h.calls).toHaveLength(0)
  })

  test("reconciling marker short-circuits to no hooks", async () => {
    const h = harness({ env: { KB_RECONCILING: "1" } })
    const hooks = await plugin(h)

    expect(Object.keys(hooks)).toHaveLength(0)
    expect(h.calls).toHaveLength(0)
  })

  test("non-project initialization never runs an unscoped list", async () => {
    const h = harness({ project: "" })
    const hooks = await plugin(h)

    expect(Object.keys(hooks)).toHaveLength(0)
    expect(h.calls).toEqual([
      { args: ["detect-project", "/repo-worktree"], cwd: "/repo-worktree" },
    ])
  })

  test("failed project detection is a no-op", async () => {
    const h = harness()
    h.dependencies.runKb = async () => {
      throw new Error("kb unavailable")
    }

    const hooks = await plugin(h)

    expect(Object.keys(hooks)).toHaveLength(0)
  })

  test("invokes reconcile on top-level session idle", async () => {
    const h = harness()
    const hooks: any = await plugin(h)
    await created(hooks, "top")

    await hooks.event({ event: { type: "session.idle", properties: { sessionID: "top" } } })

    const reconciles = h.calls.filter((call) => call.args[0] === "reconcile")
    expect(reconciles).toHaveLength(1)
    expect(reconciles[0].args).toEqual([
      "reconcile",
      "--session-id",
      "top",
      "--json",
    ])
  })

  test("reconcile argv values are literal", async () => {
    const h = harness()
    const hooks: any = await plugin(h)
    await created(hooks, "ses; rm -rf /")

    await hooks.event({
      event: { type: "session.idle", properties: { sessionID: "ses; rm -rf /" } },
    })

    const reconciles = h.calls.filter((call) => call.args[0] === "reconcile")
    expect(reconciles[0].args).toEqual([
      "reconcile",
      "--session-id",
      "ses; rm -rf /",
      "--json",
    ])
  })

  test("failure in reconcile is isolated", async () => {
    const h = harness({ reconcileError: new Error("kb offline") })
    const hooks: any = await plugin(h)
    await created(hooks, "top")

    await expect(hooks.event({ event: { type: "session.idle", properties: { sessionID: "top" } } })).resolves.toBeUndefined()
  })

  test("concurrent idle events dispatch one reconcile", async () => {
    const h = harness()
    const hooks: any = await plugin(h)
    await created(hooks, "top")
    const idle = { event: { type: "session.idle", properties: { sessionID: "top" } } }

    await Promise.all([hooks.event(idle), hooks.event(idle)])

    expect(h.calls.filter((call) => call.args[0] === "reconcile")).toHaveLength(1)
  })

  test("ignores child sessions", async () => {
    const h = harness()
    const hooks: any = await plugin(h)
    await created(hooks, "child", "parent")

    await hooks.event({ event: { type: "session.idle", properties: { sessionID: "child" } } })

    expect(h.calls.filter((call) => call.args[0] === "reconcile")).toHaveLength(0)
  })

  async function transform(hooks: any, sessionID = "top") {
    const output = { system: ["host prompt"] }
    await hooks["experimental.chat.system.transform"]({ sessionID }, output)
    return output.system.join("\n")
  }

  test("first top-level transform syncs the project once before listing", async () => {
    const h = harness()
    const hooks: any = await plugin(h)
    await created(hooks, "top")

    await transform(hooks)
    await transform(hooks)

    const syncs = h.calls.filter((call) => call.args[0] === "sync")
    expect(syncs.map((call) => call.args)).toEqual([["sync", "--project", "kanban-tui"]])
    const order = h.calls.map((call) => call.args[0])
    expect(order.indexOf("sync")).toBeLessThan(order.indexOf("list"))
  })

  test("guidance lists active features before open tasks", async () => {
    const h = harness()
    const hooks: any = await plugin(h)
    await created(hooks, "top")

    const system = await transform(hooks)

    expect(h.calls.some((call) => call.args.join(" ") === "count --json --project kanban-tui")).toBe(true)
    expect(system).toContain("Feature A (feat-a) 2/5")
    expect(system).toContain("T3 Build it")
    expect(system.indexOf("Feature A")).toBeLessThan(system.indexOf("Fix adapter"))
    expect(system).not.toContain("new 0, updated 0")
  })

  test("procedure says ODD tasks are tracked and must not be duplicated", async () => {
    const h = harness()
    const hooks: any = await plugin(h)
    await created(hooks, "top")

    const system = await transform(hooks)

    expect(system).toContain("ODD")
    expect(system).toMatch(/duplicat[^\n]*ODD/)
  })

  test("sync failure and unreadable counts still inject the open tasks", async () => {
    const h = harness({ syncError: new Error("sync exploded"), count: "not json" })
    const hooks: any = await plugin(h)
    await created(hooks, "top")

    const system = await transform(hooks)

    expect(system).toContain("Fix adapter")
    expect(system).not.toContain("Active features")
  })

  test("session-start sync is bounded to 10 seconds by default", async () => {
    const h = harness()
    const hooks: any = await plugin(h)
    await created(hooks, "top")

    await transform(hooks)

    const sync = h.calls.find((call) => call.args[0] === "sync")
    expect(sync?.timeoutMs).toBe(10_000)
  })

  test("a hanging sync times out and still injects the open tasks", async () => {
    const h = harness({ syncHangs: true, syncTimeoutMs: 20 })
    const hooks: any = await plugin(h)
    await created(hooks, "top")

    const started = Date.now()
    const system = await Promise.race([
      transform(hooks),
      new Promise<string>((resolve) => setTimeout(() => resolve("transform hung"), 1_000)),
    ])

    expect(system).not.toBe("transform hung")
    expect(system).toContain("Fix adapter")
    expect(Date.now() - started).toBeLessThan(1_000)
  })

  test("no active features prints no features block", async () => {
    const h = harness({ count: JSON.stringify({ active_features: 0, features: [] }) })
    const hooks: any = await plugin(h)
    await created(hooks, "top")

    const system = await transform(hooks)

    expect(system).not.toContain("Active features")
    expect(system).toContain("Fix adapter")
  })

  test("child sessions never sync", async () => {
    const h = harness()
    const hooks: any = await plugin(h)
    await created(hooks, "child", "parent")

    await transform(hooks, "child")

    expect(h.calls.filter((call) => call.args[0] === "sync")).toHaveLength(0)
  })

  test("production spawn does not mark first reconcile and returns core output", async () => {
    const tmp = mkdtempSync(join(tmpdir(), "kb-spawn-"))
    const log = join(tmp, "calls.log")
    const kb = join(tmp, "kb")
    writeFileSync(
      kb,
      `#!/usr/bin/env bash
echo "$@" >> "${log}"
[[ "$1" == "detect-project" ]] && { echo "proj"; exit; }
[[ "$1" == "reconcile" ]] && { echo '{"schema_version":1,"project":"proj","session_id":"'"$3"'","session_owned":[],"stale_review":[],"errors":[]}'; exit; }
echo "task"
`,
      { mode: 0o755 },
    )

    const oldPath = process.env.PATH
    process.env.PATH = `${tmp}:${oldPath}`
    try {
      const context = {
        directory: tmp,
        worktree: tmp,
        client: { session: { get: async ({ sessionID }: any) => ({ data: { id: sessionID } }) } },
      }
      const hooks: any = await Kanban(context as any, {
        hooksDisabled: () => false,
        reconciling: () => false,
      } as any)
      expect(typeof hooks.event).toBe("function")
      await created(hooks, "top")

      const output = await hooks.event({ event: { type: "session.idle", properties: { sessionID: "top" } } })
      expect(output).toContain('"schema_version":1')
      expect(output).not.toContain('"no_op":true')
      const calls = readFileSync(log, "utf-8").split("\n").filter((line) => line.startsWith("reconcile "))
      expect(calls).toEqual(["reconcile --session-id top --json"])
    } finally {
      process.env.PATH = oldPath
    }
  })
})
