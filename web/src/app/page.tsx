import Link from "next/link";
import { SiteFooter, SiteHeader } from "@/components/site-chrome";
import { InstallSteps } from "@/components/install-steps";
import { Legend, StackedBars } from "@/components/charts/stacked-bars";
import { Meter } from "@/components/charts/meter";
import { fmtUsd } from "@/lib/data/format";

// Deterministic demo data for the hero preview (no randomness → static prerender).
const DEMO_DAYS = Array.from({ length: 14 }, (_, i) => `2026-10-${String(13 + i).padStart(2, "0")}`);
const DEMO_SERIES = [
  { key: "claude", label: "Claude", index: 0, total: 0 },
  { key: "codex", label: "Codex", index: 1, total: 0 },
  { key: "cursor", label: "Cursor", index: 2, total: 0 },
  { key: "openrouter", label: "OpenRouter", index: 3, total: 0 },
];
const DEMO_VALUES = DEMO_DAYS.map((_, i) => {
  const w = (i % 7 === 5 || i % 7 === 6 ? 0.35 : 1) * (0.7 + ((i * 37) % 11) / 18);
  return [38 * w, 21 * w * (1 + (i % 3) / 4), 9 * w, 4 * w * ((i * 5) % 4)].map((v) => Math.round(v * 100) / 100);
});
DEMO_SERIES.forEach((s, si) => (s.total = DEMO_VALUES.reduce((a, r) => a + r[si], 0)));
const fmtShort = (n: number) => fmtUsd(n, { compact: true });

const TRACKS = [
  ["Tokens", "Input, output, cache read/write, reasoning — per hour, per model, per project."],
  ["API-equivalent value", "What your usage would cost at public list prices, from a versioned pricing table."],
  ["Real spend", "Subscriptions prorated per day plus actually-billed API dollars. The number your card sees."],
  ["Plan limits", "Claude 5-hour & weekly windows, Codex, Cursor and more — live %, reset countdowns."],
  ["Every machine", "One agent per laptop, server or VM. Buckets merge without double counting."],
  ["Every account", "Personal, work, API keys. Rename or hide any account label."],
];

export default function Home() {
  return (
    <>
      <SiteHeader />
      <main id="main" className="flex-1">
        {/* HERO */}
        <section className="rule-b">
          <div className="mx-auto max-w-[1240px] px-4 sm:px-6 grid grid-cols-1 lg:grid-cols-[1.15fr_1fr] gap-0">
            <div className="py-12 sm:py-16 lg:pr-10 lg:border-r-2 border-fg">
              <p className="eyebrow mb-5">
                <span className="inline-block w-2 h-2 bg-accent mr-2 align-middle blink" aria-hidden="true" />
                AI usage & cost tracker · macOS + Linux
              </p>
              <h1 className="h-display text-[46px] sm:text-[76px] lg:text-[64px] xl:text-[80px]">
                Every token.
                <br />
                Every dollar.
                <br />
                <span className="hl px-2 -mx-2 inline-block mt-1">Every machine.</span>
              </h1>
              <p className="mt-8 max-w-xl text-lg leading-snug">
                Tally runs quietly on each of your machines, reads the usage your AI tools already log, and
                syncs only the numbers to one dashboard: tokens, API-equivalent value, real spend and live
                plan limits.
              </p>
              <div className="mt-8 flex flex-wrap gap-3">
                <Link href="/login" className="btn btn-primary">
                  Get started — free
                </Link>
                <Link href="/docs" className="btn">
                  Read the docs
                </Link>
              </div>
            </div>
            <div className="py-12 sm:py-16 lg:pl-10 flex flex-col justify-center gap-5">
              <p className="label">Install in 30 seconds</p>
              <InstallSteps />
              <p className="eyebrow">Single static binary · no root · open pricing table</p>
            </div>
          </div>
        </section>

        {/* PREVIEW */}
        <section className="rule-b">
          <div className="mx-auto max-w-[1240px] px-4 sm:px-6 py-12 sm:py-16">
            <div className="panel">
              <div className="panel-head">
                <span className="label">Preview · Last 14 days · API-equivalent value</span>
                <span className="tag">Demo data</span>
              </div>
              <div className="grid grid-cols-2 md:grid-cols-4 gap-[2px] bg-fg border-b-2 border-fg">
                {[
                  ["Real spend", "$92.40"],
                  ["API-equiv value", fmtUsd(DEMO_SERIES.reduce((a, s) => a + s.total, 0))],
                  ["Tokens", "412M"],
                  ["Value multiplier", (DEMO_SERIES.reduce((a, s) => a + s.total, 0) / 92.4).toFixed(1) + "×"],
                ].map(([k, v]) => (
                  <div
                    key={k}
                    className="p-4 bg-bg"
                  >
                    <div className="eyebrow">{k}</div>
                    <div className="font-mono font-extrabold text-3xl sm:text-4xl tracking-tight mt-1 tabular-nums">{v}</div>
                  </div>
                ))}
              </div>
              <div className="p-4 sm:p-5">
                <StackedBars
                  title="Demo spend by day"
                  buckets={DEMO_DAYS}
                  granularity="day"
                  series={DEMO_SERIES}
                  values={DEMO_VALUES}
                  format={fmtShort}
                  currentBucket={DEMO_DAYS[DEMO_DAYS.length - 1]}
                />
                <div className="mt-4 flex flex-col md:flex-row md:items-end gap-6 justify-between">
                  <Legend series={DEMO_SERIES} format={fmtShort} />
                  <div className="grid gap-2 min-w-[260px]">
                    <div className="flex justify-between font-mono text-xs">
                      <span className="uppercase font-bold">Claude · 5-hour</span>
                      <span>62% · resets 1H 48M</span>
                    </div>
                    <Meter percent={62} label="Claude 5-hour window" size="sm" />
                    <div className="flex justify-between font-mono text-xs">
                      <span className="uppercase font-bold">Claude · weekly</span>
                      <span>31% · resets 3D 04H</span>
                    </div>
                    <Meter percent={31} label="Claude weekly window" size="sm" />
                  </div>
                </div>
              </div>
            </div>
          </div>
        </section>

        {/* WHAT IT TRACKS */}
        <section className="rule-b">
          <div className="mx-auto max-w-[1240px] px-4 sm:px-6 py-12 sm:py-16">
            <div className="flex items-end justify-between gap-6 mb-8">
              <h2 className="h-section text-4xl sm:text-5xl">What it tracks</h2>
              <span className="eyebrow hidden sm:block">06 metrics</span>
            </div>
            <div className="grid sm:grid-cols-2 lg:grid-cols-3 gap-[2px] bg-fg border-2 border-fg shadow-hard">
              {TRACKS.map(([t, d], i) => (
                <div
                  key={t}
                  className="p-5 bg-bg"
                >
                  <div className="font-mono text-xs font-bold mb-6">{String(i + 1).padStart(2, "0")}</div>
                  <h3 className="h-section text-xl mb-2">{t}</h3>
                  <p className="text-[15px] leading-snug text-muted">{d}</p>
                </div>
              ))}
            </div>
          </div>
        </section>

        {/* PRIVACY */}
        <section className="rule-b inv">
          <div className="mx-auto max-w-[1240px] px-4 sm:px-6 py-12 sm:py-16 grid lg:grid-cols-[1fr_1.4fr] gap-10">
            <div>
              <p className="font-mono text-xs uppercase tracking-[0.14em] opacity-70 mb-4">Privacy promise</p>
              <h2 className="h-display text-5xl sm:text-6xl">Totals out.
                <br />
                Content stays.
              </h2>
              <p className="mt-6 text-lg leading-snug max-w-md">
                Prompts, code and keys never leave your machine. The agent uploads hourly totals plus a few labels
                (hostname, project folder name, account label) — and you can read every byte with <code className="font-mono border-[1.5px] border-current px-1">tally sync --dry-run</code>.
              </p>
            </div>
            <div className="grid sm:grid-cols-2 border-2 border-current">
              <div className="p-5 border-b-2 sm:border-b-0 sm:border-r-2 border-current">
                <p className="font-mono text-xs font-bold uppercase tracking-widest mb-4">↑ Leaves your machine</p>
                <ul className="font-mono text-sm space-y-2">
                  {["Token counts", "Request counts", "Cost (USD)", "Model name", "Project folder name", "Hostname", "Hour bucket", "Plan limit %", "Account label (may be an email)"].map((x) => (
                    <li key={x} className="flex gap-2"><span aria-hidden="true">+</span>{x}</li>
                  ))}
                </ul>
              </div>
              <div className="p-5">
                <p className="font-mono text-xs font-bold uppercase tracking-widest mb-4">✕ Never leaves</p>
                <ul className="font-mono text-sm space-y-2">
                  {["Prompts", "Completions", "Source code", "File paths", "API keys", "OAuth tokens", "Cookies"].map((x) => (
                    <li key={x} className="flex gap-2 line-through decoration-2"><span aria-hidden="true" className="no-underline">−</span>{x}</li>
                  ))}
                </ul>
              </div>
            </div>
          </div>
        </section>

        {/* CTA */}
        <section>
          <div className="mx-auto max-w-[1240px] px-4 sm:px-6 py-14 sm:py-20 flex flex-col md:flex-row md:items-center justify-between gap-8">
            <h2 className="h-display text-5xl sm:text-7xl">Know your number.</h2>
            <div className="flex flex-wrap gap-3">
              <Link href="/login" className="btn btn-primary !min-h-14 !px-8 !text-sm">
                Sign in →
              </Link>
            </div>
          </div>
        </section>
      </main>
      <SiteFooter />
    </>
  );
}
