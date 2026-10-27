import type { Metadata } from "next";
import { NOINDEX } from "@/lib/seo";
import { pageUser } from "@/lib/data/auth";
import Link from "next/link";
import { headers } from "next/headers";
import { Suspense } from "react";
import { lookupDeviceCode } from "@/lib/server/device-flow";
import { SiteHeader } from "@/components/site-chrome";
import { SubmitButton } from "@/components/submit-button";
import { Countdown } from "@/components/countdown";
import { osName } from "@/lib/data/format";
import { clientIpFromHeaders, formatGeo, requestGeo } from "@/lib/server/http";
import { rateLimit } from "@/lib/server/rate-limit";
import { approveAction, denyAction } from "./actions";

export const metadata: Metadata = { title: "Approve machine", ...NOINDEX };

const one = (v: string | string[] | undefined) => (Array.isArray(v) ? v[0] : v) ?? "";

const ERRORS: Record<string, string> = {
  invalid_code: "That doesn't look like a Tally code. Codes look like ABCD-EFGH.",
  not_found: "No pending request with that code. Run `tally login` again.",
  expired: "This code expired. Run `tally login` again for a fresh one.",
  already_used: "This code was already used.",
  denied: "This request was denied.",
  too_many_devices: "This account already has the maximum number of active machines. Revoke one under Machines, then try again.",
  rate_limited: "Too many attempts. Wait a minute and try again.",
};

function Shell({ children, title, tag }: { children: React.ReactNode; title: string; tag: string }) {
  return (
    <div className="panel w-full max-w-[560px]">
      <div className="panel-head inv">
        <span className="label">{title}</span>
        <span className="font-mono text-xs">{tag}</span>
      </div>
      <div className="p-5 sm:p-7">{children}</div>
    </div>
  );
}

function CodeEntry({ error }: { error?: string }) {
  return (
    <Shell title="Connect a machine" tag="STEP 1/2">
      <h1 className="h-display text-4xl sm:text-5xl mb-3">Enter code</h1>
      <p className="text-muted mb-6">Type the code shown in your terminal after running <code className="kbd">tally login</code>.</p>
      <form method="get" action="/device" className="grid gap-3">
        <label className="grid gap-1">
          <span className="label">Device code</span>
          <input
            name="code"
            className="input !min-h-16 !text-3xl text-center tracking-[0.3em] uppercase font-bold"
            placeholder="ABCD-EFGH"
            autoComplete="one-time-code"
            autoCapitalize="characters"
            spellCheck={false}
            required
            maxLength={9}
            pattern="[A-Za-z]{4}-?[A-Za-z]{4}"
            autoFocus
          />
        </label>
        {error && <ErrorLine msg={ERRORS[error] ?? error} />}
        <button type="submit" className="btn btn-primary w-full">
          Continue →
        </button>
      </form>
    </Shell>
  );
}

function ErrorLine({ msg }: { msg: string }) {
  return (
    <p role="alert" className="border-2 border-fg p-3 font-mono text-sm flex gap-2 items-start">
      <span className="inv px-1 font-bold shrink-0">ERR</span>
      <span>{msg}</span>
    </p>
  );
}

async function DeviceInner({ searchParams }: { searchParams: PageProps<"/device">["searchParams"] }) {
  const sp = await searchParams;
  const code = one(sp.code).trim().toUpperCase();
  const done = one(sp.done);
  const err = one(sp.error);
  const user = await pageUser(code ? `/device?code=${encodeURIComponent(code)}` : "/device");

  // Only describe a code this user approved: never show another account's machine.
  const approvedInfo = done === "approved" && code ? await lookupDeviceCode(code, { forUserId: user.id }) : null;
  if (approvedInfo && (approvedInfo.status === "approved" || approvedInfo.status === "consumed")) {
    return (
      <Shell title="Machine approved" tag="DONE">
        <div className="inv inline-flex items-center justify-center w-16 h-16 text-4xl font-bold mb-6" aria-hidden="true">
          ✓
        </div>
        <h1 className="h-display text-4xl sm:text-5xl mb-3">Return to your terminal.</h1>
        <p className="mb-6">
          <strong className="font-mono">{approvedInfo.hostname || "Your machine"}</strong> is now linked to{" "}
          <strong>{user.email}</strong>. The agent will finish logging in within a few seconds.
        </p>
        <div className="cmd mb-6">
          <span className="opacity-60">$ </span>tally status{"\n"}
          <span className="opacity-60"># the background service syncs every 5 minutes and updates itself daily</span>
        </div>
        <Link href="/dashboard" className="btn">
          Open dashboard →
        </Link>
      </Shell>
    );
  }
  if (done === "denied") {
    return (
      <Shell title="Request denied" tag="DONE">
        <div className="hatch border-2 border-fg w-16 h-16 mb-6" aria-hidden="true" />
        <h1 className="h-display text-4xl sm:text-5xl mb-3">Denied.</h1>
        <p className="mb-6">The machine was not linked. You can close this tab.</p>
        <Link href="/dashboard" className="btn">
          Go to dashboard
        </Link>
      </Shell>
    );
  }

  if (!code) return <CodeEntry />;

  // Code lookups reveal a pending machine's details, so they are throttled like approve/deny.
  const h = await headers();
  const ip = clientIpFromHeaders(h);
  const ipLimit = await rateLimit(`device-lookup-ip:${ip}`, 60, 60_000);
  const userLimit = ipLimit.ok ? await rateLimit(`device-lookup:${user.id}`, 30, 60_000) : ipLimit;
  if (!ipLimit.ok || !userLimit.ok) return <CodeEntry error="rate_limited" />;

  let info = await lookupDeviceCode(code);
  // A code that is no longer pending is only shown to the account that acted on it.
  if (info && info.status !== "pending") info = await lookupDeviceCode(code, { forUserId: user.id });
  if (!info) return <CodeEntry error={err || "not_found"} />;
  const usable = info.status === "pending" && !info.expired;
  const from = formatGeo(info.requestGeo);
  const here = requestGeo(h);
  // Same country is not proof, but a different one is a strong phishing signal.
  const elsewhere = Boolean(info.requestGeo.country && here.country && info.requestGeo.country !== here.country);

  return (
    <Shell title="Approve this machine?" tag="STEP 2/2">
      <p className="eyebrow mb-2">Code</p>
      <p className="font-mono text-4xl sm:text-5xl font-extrabold tracking-[0.18em] mb-6">{info.userCode}</p>
      <dl className="grid grid-cols-[110px_1fr] gap-[2px] bg-fg border-2 border-fg font-mono text-sm mb-6">
        {[
          ["Requested from", from || "unknown location"],
          ["Hostname", info.hostname || "—"],
          ["System", `${osName(info.os)} · ${info.arch || "—"}`],
          ["Agent", `tally ${info.agentVersion}`.trim()],
          ["Account", user.email],
        ].map(([k, v]) => (
          <div key={k} className="contents">
            <dt className="bg-bg px-3 py-2 label text-muted">{k}</dt>
            <dd className="bg-bg px-3 py-2 break-all">{v}</dd>
          </div>
        ))}
        <dt className="bg-bg px-3 py-2 label text-muted">Expires</dt>
        <dd className="bg-bg px-3 py-2">
          {info.expired ? "expired" : <Countdown to={info.expiresAt.toISOString()} prefix="in " />}
        </dd>
      </dl>
      {err && <div className="mb-4"><ErrorLine msg={ERRORS[err] ?? err} /></div>}
      {usable && elsewhere && (
        <p role="alert" className="border-2 border-fg p-3 mb-5 text-sm flex gap-2 items-start">
          <span className="inv px-1 font-bold shrink-0 font-mono">WARN</span>
          <span>
            This request came from <strong>{from}</strong>, a different country from where you are now
            {formatGeo(here) ? ` (${formatGeo(here)})` : ""}. If someone sent you this code or link, deny it: approving
            gives their machine access to your account.
          </span>
        </p>
      )}
      {usable ? (
        <>
          <p className="text-sm mb-5">
            Only approve if you just ran <code className="kbd">tally login</code> yourself and this code matches your
            terminal. Never approve a code someone else sent you. Hostname, system and agent are reported by the machine
            and are not verified; the location is approximate. An approved machine can upload usage numbers to your
            account.{process.env.RESEND_API_KEY ? " You'll get an email when it links." : ""}
          </p>
          <div className="grid grid-cols-2 gap-4">
            <form action={denyAction}>
              <input type="hidden" name="code" value={info.userCode} />
              <SubmitButton className="btn w-full" pendingText="Denying…">
                Deny
              </SubmitButton>
            </form>
            <form action={approveAction}>
              <input type="hidden" name="code" value={info.userCode} />
              <SubmitButton className="btn btn-primary w-full" pendingText="Approving…">
                Approve
              </SubmitButton>
            </form>
          </div>
        </>
      ) : (
        <ErrorLine
          msg={
            info.expired
              ? ERRORS.expired
              : info.status === "denied"
                ? ERRORS.denied
                : "This code was already approved. Return to your terminal."
          }
        />
      )}
    </Shell>
  );
}

export default function DevicePage({ searchParams }: PageProps<"/device">) {
  return (
    <>
      <SiteHeader />
      <main id="main" className="flex-1 grid place-items-center px-4 py-12 sm:py-20">
        <Suspense fallback={<div className="panel w-full max-w-[560px] h-80 skeleton" />}>
          <DeviceInner searchParams={searchParams} />
        </Suspense>
      </main>
    </>
  );
}
