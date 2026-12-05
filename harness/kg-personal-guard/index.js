import { evaluateExecution, normalizeConfig } from './guard-core.js'

export const name = 'kg-personal-guard'
export const inject = ['tools']

export function apply(ctx, config = {}) {
  const normalized = normalizeConfig(config)
  ctx.on('tools/pre-execute', async (exec, next) => {
    const ours = await evaluateExecution(exec, normalized)
    if (ours.kind === 'deny') return ours
    return next()
  }, { prepend: true })
}
