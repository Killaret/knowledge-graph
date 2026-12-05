import { evaluateExecution, normalizeConfig } from './guard-core.js'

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
  ctx.on('tools/pre-execute', async (exec, next) => {
    const ours = await evaluateExecution(exec, normalized)
    if (ours.kind === 'deny') return ours
    return next()
  }, { prepend: true })
}
