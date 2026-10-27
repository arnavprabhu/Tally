"use client";

import { useState } from "react";
import { useRouter } from "next/navigation";
import { authClient } from "@/lib/auth-client";
import { safeNext } from "@/lib/safe-next";

const ICONS: Record<string, React.ReactNode> = {
  github: (
    <svg width="18" height="18" viewBox="0 0 16 16" aria-hidden="true" fill="currentColor">
      <path d="M8 0C3.58 0 0 3.58 0 8c0 3.54 2.29 6.53 5.47 7.59.4.07.55-.17.55-.38 0-.19-.01-.82-.01-1.49-2.01.37-2.53-.49-2.69-.94-.09-.23-.48-.94-.82-1.13-.28-.15-.68-.52-.01-.53.63-.01 1.08.58 1.23.82.72 1.21 1.87.87 2.33.66.07-.52.28-.87.51-1.07-1.78-.2-3.64-.89-3.64-3.95 0-.87.31-1.59.82-2.15-.08-.2-.36-1.02.08-2.12 0 0 .67-.21 2.2.82.64-.18 1.32-.27 2-.27.68 0 1.36.09 2 .27 1.53-1.04 2.2-.82 2.2-.82.44 1.1.16 1.92.08 2.12.51.56.82 1.27.82 2.15 0 3.07-1.87 3.75-3.65 3.95.29.25.54.73.54 1.48 0 1.07-.01 1.93-.01 2.2 0 .21.15.46.55.38A8.01 8.01 0 0016 8c0-4.42-3.58-8-8-8z" />
    </svg>
  ),
  google: (
    <svg width="18" height="18" viewBox="0 0 24 24" aria-hidden="true" fill="currentColor">
      <path d="M21.6 12.23c0-.68-.06-1.36-.18-2.02H12v3.83h5.39a4.6 4.6 0 0 1-2 3.02v2.5h3.23c1.9-1.75 2.98-4.32 2.98-7.33zM12 22c2.7 0 4.96-.9 6.62-2.43l-3.23-2.5c-.9.6-2.04.95-3.39.95-2.6 0-4.81-1.76-5.6-4.12H3.07v2.59A10 10 0 0 0 12 22zm-5.6-8.1a6 6 0 0 1 0-3.8V7.51H3.07a10 10 0 0 0 0 8.98L6.4 13.9zM12 5.98c1.47 0 2.79.5 3.83 1.5l2.86-2.86A9.6 9.6 0 0 0 12 2a10 10 0 0 0-8.93 5.51L6.4 10.1C7.19 7.74 9.4 5.98 12 5.98z" />
    </svg>
  ),
};

const NAMES: Record<string, string> = { github: "GitHub", google: "Google" };

type Notice = { tag: string; text: string };

function Divider({ label }: { label: string }) {
  return (
    <div className="flex items-center gap-3" aria-hidden="true">
      <span className="h-[2px] flex-1 bg-fg" />
      <span className="label">{label}</span>
      <span className="h-[2px] flex-1 bg-fg" />
    </div>
  );
}

export function LoginForm({ providers, next: rawNext }: { providers: string[]; next: string }) {
  const router = useRouter();
  // Already sanitised on the server; re-check so this component is safe on its own.
  const next = safeNext(rawNext);
  const [busy, setBusy] = useState<string | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [notice, setNotice] = useState<Notice | null>(null);
  const [mode, setMode] = useState<"in" | "up" | "forgot">("in");

  function start(key: string) {
    setError(null);
    setNotice(null);
    setBusy(key);
  }

  async function social(p: string) {
    start(p);
    const { error } = await authClient.signIn.social({ provider: p, callbackURL: next });
    if (error) {
      setError(error.message ?? "Sign-in failed");
      setBusy(null);
    }
  }

  async function onMagic(e: React.FormEvent<HTMLFormElement>) {
    e.preventDefault();
    const email = String(new FormData(e.currentTarget).get("email") ?? "").trim();
    start("magic");
    const { error } = await authClient.signIn.magicLink({
      email,
      callbackURL: next,
      newUserCallbackURL: next,
      errorCallbackURL: "/login?error=link",
    });
    setBusy(null);
    if (error) return setError(error.message ?? "Could not send the link");
    setNotice({ tag: "SENT", text: `Check ${email}. The sign-in link works once and expires in 10 minutes.` });
  }

  async function onPassword(e: React.FormEvent<HTMLFormElement>) {
    e.preventDefault();
    const fd = new FormData(e.currentTarget);
    const email = String(fd.get("email") ?? "").trim();
    const password = String(fd.get("password") ?? "");
    const name = String(fd.get("name") ?? "").trim() || email.split("@")[0];
    start("password");

    if (mode === "forgot") {
      const { error } = await authClient.requestPasswordReset({ email, redirectTo: "/reset-password" });
      setBusy(null);
      if (error) return setError(error.message ?? "Could not send the reset email");
      setNotice({ tag: "SENT", text: `If ${email} has a Tally password, a reset link is on its way.` });
      return;
    }

    if (mode === "up") {
      const { error } = await authClient.signUp.email({ email, password, name, callbackURL: next });
      setBusy(null);
      if (error) return setError(error.message ?? "Could not create the account");
      setNotice({ tag: "VERIFY", text: `Account created. Confirm it from the email we sent to ${email}, then you're in.` });
      return;
    }

    const { error } = await authClient.signIn.email({ email, password, callbackURL: next });
    if (error) {
      setBusy(null);
      if (error.status === 403) {
        setNotice({ tag: "VERIFY", text: `Confirm your email first. We just re-sent the link to ${email}.` });
        return;
      }
      return setError(error.message ?? "Wrong email or password");
    }
    router.replace(next);
    router.refresh();
  }

  return (
    <div className="grid gap-6">
      {/* 1. social */}
      {providers.length > 0 && (
        <div className="grid gap-3">
          {providers.map((p) => (
            <button
              key={p}
              type="button"
              className="btn btn-primary !min-h-12 w-full !justify-between"
              onClick={() => social(p)}
              disabled={busy !== null}
            >
              <span className="flex items-center gap-3">
                {ICONS[p]}
                {busy === p ? "Redirecting…" : `Continue with ${NAMES[p] ?? p}`}
              </span>
              <span aria-hidden="true">→</span>
            </button>
          ))}
        </div>
      )}

      {/* 2. magic link */}
      {providers.length > 0 && <Divider label="or email me a link" />}
      <form onSubmit={onMagic} className="grid gap-3">
        <label className="grid gap-1">
          <span className="label">Email</span>
          <input className="input" name="email" type="email" required autoComplete="email" placeholder="you@example.com" />
        </label>
        <button type="submit" className="btn w-full !justify-between" disabled={busy !== null}>
          <span>{busy === "magic" ? "Sending…" : "Send magic link"}</span>
          <span aria-hidden="true">→</span>
        </button>
      </form>

      {/* 3. email + password */}
      <Divider label="or use a password" />
      <div className="panel-flat">
        <div className="panel-head">
          <span className="label">{mode === "forgot" ? "Reset password" : "Password"}</span>
          <div className="seg" role="group" aria-label="Password mode">
            <button type="button" aria-pressed={mode === "in"} onClick={() => setMode("in")}>
              Sign in
            </button>
            <button type="button" aria-pressed={mode === "up"} onClick={() => setMode("up")}>
              Sign up
            </button>
          </div>
        </div>
        <form onSubmit={onPassword} className="p-4 grid gap-3">
          {mode === "up" && (
            <label className="grid gap-1">
              <span className="label">Name</span>
              <input className="input" name="name" autoComplete="name" placeholder="Ada Lovelace" />
            </label>
          )}
          <label className="grid gap-1">
            <span className="label">Email</span>
            <input className="input" name="email" type="email" required autoComplete="email" placeholder="you@example.com" />
          </label>
          {mode !== "forgot" && (
            <label className="grid gap-1">
              <span className="label">Password</span>
              <input
                className="input"
                name="password"
                type="password"
                required
                minLength={8}
                autoComplete={mode === "up" ? "new-password" : "current-password"}
              />
            </label>
          )}
          <button type="submit" className="btn w-full mt-1" disabled={busy !== null}>
            {busy === "password"
              ? "Working…"
              : mode === "up"
                ? "Create account"
                : mode === "forgot"
                  ? "Email me a reset link"
                  : "Sign in"}
          </button>
          <button
            type="button"
            className="link font-mono text-xs justify-self-start"
            onClick={() => setMode(mode === "forgot" ? "in" : "forgot")}
          >
            {mode === "forgot" ? "← Back to sign in" : "Forgot password?"}
          </button>
        </form>
      </div>

      {notice && (
        <p role="status" className="border-2 border-fg p-3 font-mono text-sm flex gap-2">
          <span className="inv px-1 font-bold">{notice.tag}</span> {notice.text}
        </p>
      )}
      {error && (
        <p role="alert" className="border-2 border-fg p-3 font-mono text-sm flex gap-2">
          <span className="inv px-1 font-bold">ERR</span> {error}
        </p>
      )}
    </div>
  );
}
