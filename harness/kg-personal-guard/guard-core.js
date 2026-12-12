import { spawn } from 'node:child_process'
import { appendFileSync, existsSync, mkdirSync } from 'node:fs'
import os from 'node:os'
import path from 'node:path'
import process from 'node:process'
import { fileURLToPath } from 'node:url'

export const SHELL_TOOLS = new Set(['bash', 'pwsh'])
// Persistent terminals execute whatever text is sent to them; the command
// text lives in `text`, not `command` (verified against dsh-tool-terminal
// of 0.2.2-rc.5: terminal_send { sessionId, text, submit? }).
export const TERMINAL_TOOLS = new Set(['terminal_send'])
export const DEFAULT_GUARD_SCRIPT = 'scripts/devops/guard-personal-data.py'
export const DEFAULT_TIMEOUT_MS = 15000

const KG_BACKUP_HINT = 'См. skill kg-backup: там порядок резервного копирования и восстановления Personal-стека.'

export function normalizeConfig(config = {}) {
  if (config === null || typeof config !== 'object' || Array.isArray(config)) {
    throw new Error('kg-personal-guard: config must be an object')
  }
  const out = {
    guardScript: DEFAULT_GUARD_SCRIPT,
    pythonCommand: 'python',
    timeoutMs: DEFAULT_TIMEOUT_MS,
    repoRoot: undefined,
    backupDir: undefined,
    backupMaxAgeHours: undefined,
    logFile: undefined,
  }
  for (const key of ['guardScript', 'pythonCommand', 'repoRoot', 'backupDir', 'logFile']) {
    if (config[key] !== undefined) {
      if (typeof config[key] !== 'string' || config[key].trim() === '') {
        throw new Error(`kg-personal-guard: ${key} must be a non-empty string`)
      }
      out[key] = config[key]
    }
  }
  if (config.timeoutMs !== undefined) {
    if (!Number.isInteger(config.timeoutMs) || config.timeoutMs < 1000) {
      throw new Error('kg-personal-guard: timeoutMs must be an integer >= 1000')
    }
    out.timeoutMs = config.timeoutMs
  }
  if (config.backupMaxAgeHours !== undefined) {
    const value = Number(config.backupMaxAgeHours)
    if (!Number.isFinite(value) || value <= 0) {
      throw new Error('kg-personal-guard: backupMaxAgeHours must be a positive number')
    }
    out.backupMaxAgeHours = String(config.backupMaxAgeHours)
  }
  return out
}

function* walkUp(start) {
  if (typeof start !== 'string' || start.trim() === '') return
  let current = path.resolve(start)
  while (true) {
    yield current
    const parent = path.dirname(current)
    if (parent === current) return
    current = parent
  }
}

function packageRepoRoot() {
  const here = path.dirname(fileURLToPath(import.meta.url))
  return path.resolve(here, '..', '..')
}

function hasGuard(root, guardScript) {
  return typeof root === 'string' && existsSync(path.join(root, guardScript))
}

export function resolveRepoRoot(config = {}, workdir, env = process.env) {
  const normalized = normalizeConfig(config)
  for (const explicit of [normalized.repoRoot, env.KG_REPO_ROOT]) {
    if (explicit === undefined) continue
    if (hasGuard(explicit, normalized.guardScript)) return path.resolve(explicit)
    throw new Error(`kg-personal-guard: configured repo root has no ${normalized.guardScript}: ${explicit}`)
  }
  for (const start of [workdir, packageRepoRoot(), process.cwd()]) {
    for (const candidate of walkUp(start)) {
      if (hasGuard(candidate, normalized.guardScript)) return candidate
    }
  }
  const tried = [normalized.repoRoot, env.KG_REPO_ROOT, workdir, packageRepoRoot(), process.cwd()]
    .filter(Boolean).join('; ')
  throw new Error(`kg-personal-guard: cannot find ${normalized.guardScript}; tried: ${tried}`)
}

export function defaultLogPath(env = process.env) {
  const base = env.LOCALAPPDATA && env.LOCALAPPDATA.trim() !== '' ? env.LOCALAPPDATA : os.tmpdir()
  return path.join(base, 'kg-personal-guard', 'guard-log.jsonl')
}

export function appendGuardLog(logFile, entry) {
  // Logging is diagnostic only: it must never break or delay a decision.
  try {
    mkdirSync(path.dirname(logFile), { recursive: true })
    appendFileSync(logFile, JSON.stringify(entry) + '\n')
  } catch {
    // deliberately swallowed
  }
}

export function shellCommandOf(exec) {
  if (!exec) return undefined
  if (SHELL_TOOLS.has(exec.name)) {
    const command = exec.arguments?.command
    return typeof command === 'string' && command.trim() !== '' ? command : undefined
  }
  if (TERMINAL_TOOLS.has(exec.name)) {
    const text = exec.arguments?.text
    return typeof text === 'string' && text.trim() !== '' ? text : undefined
  }
  return undefined
}

function withSkillHint(reason) {
  const text = String(reason || 'команда отклонена сторожем Personal-стека')
  return text.includes('kg-backup') ? text : `${text}\n${KG_BACKUP_HINT}`
}

export function denial(reason) {
  return { kind: 'deny', reason: withSkillHint(reason) }
}

export function parseGuardOutput({ stdout = '', stderr = '', code = 0, signal = null, timedOut = false, spawnError = null }) {
  if (timedOut) return denial('проверка бэкапа Personal-стека превысила таймаут; команда не выполнена')
  if (spawnError) return denial(`не удалось запустить scripts/devops/guard-personal-data.py: ${spawnError.message || spawnError}`)
  if (code !== 0 || signal) {
    const detail = String(stderr || stdout || `exit ${code ?? signal}`).trim()
    return denial(`сторож Personal-стека завершился с ошибкой; команда не выполнена: ${detail}`)
  }
  const text = String(stdout).trim()
  if (!text) return { kind: 'allow' }
  let payload
  try {
    payload = JSON.parse(text)
  } catch {
    return denial(`сторож Personal-стека вернул не-JSON ответ; команда не выполнена: ${text.slice(0, 300)}`)
  }
  const hook = payload?.hookSpecificOutput
  if (hook?.permissionDecision === 'deny') return denial(hook.permissionDecisionReason)
  if (typeof payload?.systemMessage === 'string') return { kind: 'allow' }
  return denial('сторож Personal-стека вернул ответ без решения; команда не выполнена')
}

export function runPythonGuard(command, options) {
  const normalized = normalizeConfig(options.config)
  const repoRoot = options.repoRoot
  const script = path.join(repoRoot, normalized.guardScript)
  const payload = JSON.stringify({ tool_name: 'Bash', tool_input: { command } })
  const env = { ...(options.env || process.env) }
  if (normalized.backupDir !== undefined) env.KG_BACKUP_DIR = normalized.backupDir
  if (normalized.backupMaxAgeHours !== undefined) env.KG_BACKUP_MAX_AGE_HOURS = normalized.backupMaxAgeHours

  return new Promise((resolve) => {
    let stdout = ''
    let stderr = ''
    let settled = false
    let child
    let timer
    const finish = (extra) => {
      if (settled) return
      settled = true
      if (timer) clearTimeout(timer)
      resolve(parseGuardOutput({ stdout, stderr, ...extra }))
    }
    try {
      child = spawn(normalized.pythonCommand, [script], {
        cwd: repoRoot,
        env,
        windowsHide: true,
        stdio: ['pipe', 'pipe', 'pipe'],
      })
    } catch (error) {
      finish({ spawnError: error })
      return
    }
    timer = setTimeout(() => {
      try { child.kill() } catch {}
      finish({ timedOut: true })
    }, normalized.timeoutMs)
    child.stdout.on('data', chunk => { stdout += chunk.toString() })
    child.stderr.on('data', chunk => { stderr += chunk.toString() })
    child.on('error', error => finish({ spawnError: error }))
    child.on('close', (code, signal) => finish({ code, signal }))
    child.stdin.on('error', () => {})
    child.stdin.end(payload)
  })
}

export async function evaluateExecution(exec, config = {}, env = process.env) {
  const command = shellCommandOf(exec)
  if (command === undefined) return { kind: 'allow' }
  const normalized = normalizeConfig(config)
  let repoRoot
  try {
    repoRoot = resolveRepoRoot(normalized, exec.arguments?.workdir, env)
  } catch (error) {
    return denial(error.message)
  }
  return runPythonGuard(command, { config: normalized, repoRoot, env })
}
