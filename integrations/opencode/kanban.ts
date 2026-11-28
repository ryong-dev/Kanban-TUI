import type { Plugin } from "@opencode-ai/plugin"

const MEMORY_TOOL = "engram_mem_save"
// SYNC_TIMEOUT_MS bounds the session-start sync, matching the Claude hook's
// `timeout 10`: a slow or stuck scan must not hold up the first prompt.
const SYNC_TIMEOUT_MS = 10_000
const GUIDANCE_START = "<!-- kb-opencode-guidance:start -->"
const GUIDANCE_END = "<!-- kb-opencode-guidance:end -->"
const MIRRORED_TYPES = new Set([
  "bugfix",
  "decision",
  "architecture",
  "discovery",
  "pattern",
  "config",
])

const OPERATING_PROCEDURE = `## kb task and note procedure

- A task completes only when its checkable condition is true. State that condition as: \`this is closed when ___\`.
- A note is a completed, confirmed, or observed fact. Notes do not have a lifecycle.
- Search the current project tasks before adding work and avoid duplicates.
- Close completed tasks and move active tasks promptly so the board reflects reality.
- ODD feature docs (\`odd/tasks/\`) are synced into kb automatically at session start; each doc task becomes a kb task scoped to its feature, and checking a box in the doc closes it. Never file kb tasks that duplicate ODD tasks, and do not move or close ODD tasks with kb; update the feature doc instead.
- Never put local kb task IDs in repository artifacts, including source, tests, documentation, commits, issues, or pull requests.`

type SessionInfo = {
  id?: string
  parentID?: string
}

type ApiResult<T> = {
  data?: T
  error?: unknown
}

type SessionClient = {
  get: (parameters: unknown) => Promise<ApiResult<SessionInfo> | SessionInfo | undefined>
}

type PluginContext = {
  client: { session: SessionClient }
  directory: string
  worktree?: string
}

type KanbanDependencies = {
  hooksDisabled: () => boolean
  reconciling: () => boolean
  runKb: (args: readonly string[], cwd: string, timeoutMs?: number) => Promise<string | undefined>
  syncTimeoutMs: number
}

// withTimeout resolves to undefined once ms elapse, leaving the slower
// promise to settle unobserved.
function withTimeout<T>(promise: Promise<T>, ms: number): Promise<T | undefined> {
  let timer: ReturnType<typeof setTimeout> | undefined
  const expired = new Promise<undefined>((resolve) => {
    timer = setTimeout(() => resolve(undefined), ms)
  })
  return Promise.race([promise, expired]).finally(() => clearTimeout(timer))
}

// runKb runs kb and returns its trimmed stdout, or undefined on any failure.
// With timeoutMs the child is killed once that much time has passed.
async function runKb(args: readonly string[], cwd: string, timeoutMs?: number): Promise<string | undefined> {
  let timer: ReturnType<typeof setTimeout> | undefined
  try {
    const bun = (globalThis as any).Bun
    const child = bun.spawn(["kb", ...args], {
      cwd,
      stdin: "ignore",
      stdout: "pipe",
      stderr: "ignore",
      env: bun.env,
    })
    if (timeoutMs !== undefined) timer = setTimeout(() => child.kill(), timeoutMs)
    const stdout = await new Response(child.stdout).text()
    if ((await child.exited) !== 0) return undefined
    return stdout.trim()
  } catch {
    return undefined
  } finally {
    clearTimeout(timer)
  }
}

const defaultDependencies: KanbanDependencies = {
  hooksDisabled: () => (globalThis as any).process?.env?.KB_HOOKS_DISABLED === "1",
  reconciling: () => (globalThis as any).process?.env?.KB_RECONCILING === "1",
  runKb,
  syncTimeoutMs: SYNC_TIMEOUT_MS,
}

type ActiveFeature = {
  id?: unknown
  title?: unknown
  done?: unknown
  total?: unknown
  active?: unknown
}

// featuresBlock renders the active features from `kb count --json`. Anything
// unreadable yields no block: the open task list must still be injected.
function featuresBlock(project: string, countJson: string | undefined): string {
  if (!countJson) return ""
  let features: ActiveFeature[]
  try {
    const parsed = JSON.parse(countJson)
    features = Array.isArray(parsed?.features) ? parsed.features : []
  } catch {
    return ""
  }
  const lines = features
    .filter((f) => typeof f?.id === "string" && typeof f?.title === "string")
    .map((f) => {
      const active = typeof f.active === "string" && f.active ? ` · active: ${f.active}` : ""
      return `- ${f.title} (${f.id}) ${Number(f.done) || 0}/${Number(f.total) || 0}${active}`
    })
  if (lines.length === 0) return ""
  return `### Active features for ${project} (from ODD feature docs, synced automatically)\n\n${lines.join("\n")}\n\n`
}

function dataFrom<T>(result: ApiResult<T> | T | undefined): T | undefined {
  if (!result || typeof result !== "object") return undefined
  if ("error" in result && result.error) return undefined
  if ("data" in result) return result.data
  return result as T
}

function removeExistingGuidance(system: string[]): void {
  const block = new RegExp(`\\n?${GUIDANCE_START}[\\s\\S]*?${GUIDANCE_END}`, "g")
  for (let index = 0; index < system.length; index++) {
    system[index] = system[index].replace(block, "")
  }
}

function appendGuidance(system: string[], guidance: string): void {
  removeExistingGuidance(system)
  if (system.length === 0) {
    system.push(guidance)
    return
  }
  system[system.length - 1] += `\n\n${guidance}`
}

const Kanban = (async (rawContext, rawOptions) => {
  const overrides = (rawOptions ?? {}) as Partial<KanbanDependencies>
  const dependencies = { ...defaultDependencies, ...overrides }
  try {
    if (dependencies.hooksDisabled()) return {}
    if (dependencies.reconciling()) return {}

    const context = rawContext as unknown as PluginContext
    const cwd = context.worktree || context.directory
    const project = (await dependencies.runKb(["detect-project", cwd], cwd))?.trim()
    if (!project) return {}

    const sessionKinds = new Map<string, "top-level" | "child">()
    const reconcileDispatched = new Set<string>()
    const syncDispatched = new Set<string>()

    const rememberSession = (info: SessionInfo | undefined): boolean => {
      if (!info?.id) return false
      const kind = info.parentID ? "child" : "top-level"
      sessionKinds.set(info.id, kind)
      return kind === "top-level"
    }

    const isTopLevel = async (sessionID: string): Promise<boolean> => {
      const known = sessionKinds.get(sessionID)
      if (known) return known === "top-level"

      try {
        const result = await context.client.session.get({
          sessionID,
          directory: cwd,
          path: { id: sessionID },
          query: { directory: cwd },
        })
        const info = dataFrom(result)
        return rememberSession(info)
      } catch {
        return false
      }
    }

    const hooks = {
      event: async ({ event }: { event: any }) => {
        try {
          if (event.type === "session.created") {
            rememberSession(event.properties?.info)
            return
          }

          if (event.type === "session.deleted") {
            const sessionID = event.properties?.info?.id
            if (sessionID) {
              sessionKinds.delete(sessionID)
              syncDispatched.delete(sessionID)
            }
            return
          }

          if (event.type !== "session.idle") return
          const sessionID = event.properties?.sessionID
          if (!sessionID || !(await isTopLevel(sessionID))) return
          if (reconcileDispatched.has(sessionID)) return
          reconcileDispatched.add(sessionID)
          return await dependencies.runKb(["reconcile", "--session-id", sessionID, "--json"], cwd)
        } catch {
          // Kanban automation is advisory and must never break OpenCode.
        }
      },

      "experimental.chat.system.transform": async (
        input: { sessionID?: string },
        output: { system: string[] },
      ) => {
        try {
          const sessionID = input.sessionID
          if (!sessionID || !(await isTopLevel(sessionID))) return
          // Session start: sync this project's ODD docs once per top-level
          // session, so the features below reflect the docs on disk. It is
          // bounded by syncTimeoutMs; its output, failures and timeouts never
          // reach the prompt.
          if (!syncDispatched.has(sessionID)) {
            syncDispatched.add(sessionID)
            try {
              const timeoutMs = dependencies.syncTimeoutMs
              await withTimeout(dependencies.runKb(["sync", "--project", project], cwd, timeoutMs), timeoutMs)
            } catch {
              // A failed sync only means slightly stale features.
            }
          }
          let countJson: string | undefined
          try {
            countJson = await dependencies.runKb(["count", "--json", "--project", project], cwd)
          } catch {
            countJson = undefined
          }
          const tasks = await dependencies.runKb(["list", "--project", project], cwd)
          if (tasks === undefined) return

          const guidance = `${GUIDANCE_START}\n${OPERATING_PROCEDURE}\n\n${featuresBlock(project, countJson)}### Current open tasks for ${project}\n\n${tasks}\n${GUIDANCE_END}`
          appendGuidance(output.system, guidance)
        } catch {
          // Best effort: preserve the host prompt unchanged on failure.
        }
      },

      "tool.execute.after": async (input: {
        tool: string
        sessionID: string
        args: unknown
      }) => {
        try {
          if (input.tool !== MEMORY_TOOL) return
          if (!input.sessionID || !(await isTopLevel(input.sessionID))) return
          if (!input.args || typeof input.args !== "object" || Array.isArray(input.args)) return

          const args = input.args as Record<string, unknown>
          if (typeof args.type !== "string" || !MIRRORED_TYPES.has(args.type)) return
          if (typeof args.title !== "string" || !args.title.trim()) return

          const command = [
            "note",
            "--project",
            project,
            "--source",
            "hook-post",
          ]
          if (typeof args.topic_key === "string" && args.topic_key.trim()) {
            command.push("--scope", args.topic_key.trim())
          }
          if (typeof args.content === "string" && args.content.trim()) {
            command.push("--body", args.content)
          }
          command.push("--", args.title.trim())
          await dependencies.runKb(command, cwd)
        } catch {
          // Mirroring memory into kb is best effort.
        }
      },
    }

    return hooks
  } catch {
    return {}
  }
}) satisfies Plugin

export default Kanban
