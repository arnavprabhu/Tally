// API list prices from pricing.json (agent/internal/pricing; served as /pricing.json),
// resolved the way the agent resolves them (pricing.CostAt): at the rate in effect in
// the usage's own hour, so a price change never re-prices earlier usage.
//
// Used by ingest to price rows an agent reported at $0 (a model its embedded table did
// not know yet) and by scripts/backfill-pricing.mjs for rows recorded before that.

/**
 * Value of a table key at a time: the first history entry (oldest first) that had not
 * ended yet, else the latest value. Mirrors modelAt/aliasAt in agent/internal/pricing.
 */
function valueAt(past, latest, key, at) {
  const entries = [...(past[key] ?? [])].sort((a, b) => Date.parse(a.until) - Date.parse(b.until));
  for (const e of entries) if (at < Date.parse(e.until)) return e;
  return latest[key] ?? null;
}

/**
 * @param {any} table parsed pricing.json
 * @returns {(provider: string, model: string, hour: string | Date) => {input:number, output:number, cache_read?:number, cache_write?:number} | null}
 *   price of a canonical model name in an hour: exact key, alias, then the provider's prefixed key.
 */
export function makePricer(table) {
  const models = table?.models ?? {};
  const aliases = table?.aliases ?? {};
  const pastModels = table?.history?.models ?? {};
  const pastAliases = table?.history?.aliases ?? {};
  return (provider, model, hour) => {
    if (!model) return null;
    const at = new Date(hour).getTime();
    const modelAt = (k) => valueAt(pastModels, models, k, at);
    const tryKey = (k) => {
      const direct = modelAt(k);
      if (direct && typeof direct.input === "number") return direct;
      const alias = valueAt(pastAliases, aliases, k, at);
      const target = typeof alias === "string" ? alias : alias?.target;
      const p = target ? modelAt(target) : null;
      return p && typeof p.input === "number" ? p : null;
    };
    return tryKey(model) ?? tryKey(`${provider}/${model}`) ?? null;
  };
}

/** Cost of one usage row's tokens at price p (USD per token). Reasoning is priced as output. */
export function costOf(p, r) {
  const input = Number(r.input_tokens ?? 0);
  const output = Number(r.output_tokens ?? 0);
  const reasoning = Number(r.reasoning_tokens ?? 0);
  const cacheRead = Number(r.cache_read_tokens ?? 0);
  const cacheWrite = Number(r.cache_write_tokens ?? 0);
  const cr = p.cache_read ?? p.input;
  const cw = p.cache_write ?? p.input;
  return input * p.input + (output + reasoning) * (p.output ?? 0) + cacheRead * cr + cacheWrite * cw;
}
