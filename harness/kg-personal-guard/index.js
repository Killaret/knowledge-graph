import { appendGuardLog, defaultLogPath, evaluateExecution, normalizeConfig, shellCommandOf } from './guard-core.js'

export const name = 'kg-personal-guard'
export const inject = ['tools']

export const runtimeState = {
  applyCount: 0,
  lastAppliedAt: undefined,
  lastConfigKeys: [],
}

export function apply(ctx, config = {}) {
  const normalized = normalizeConfig(config)
  runtimeState.applyCount += 1
  runtimeState.lastAppliedAt = new Date().toISOString()
  runtimeState.lastConfigKeys = Object.keys(normalized).filter(key => normalized[key] !== undefined)
  const logFile = normalized.logFile || defaultLogPath()
  const listener = async (exec, next) => {
    const intercepted = shellCommandOf(exec) !== undefined
    const ours = await evaluateExecution(exec, normalized)
    const denied = ours.kind === 'deny'
    const decision = denied ? ours : await next()
    appendGuardLog(logFile, {
      ts: new Date().toISOString(),
      tool: exec?.name,
      intercepted,
      decision: decision?.kind,
      reason: denied ? String(ours.reason || '').slice(0, 200) : undefined,
    })
    return decision
  }
  runtimeState.registeredListener = listener
  ctx.on('tools/pre-execute', listener, { prepend: true })
}
