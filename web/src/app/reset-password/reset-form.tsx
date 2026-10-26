"use client";

import Link from "next/link";
import { useState } from "react";
import { useSearchParams } from "next/navigation";
import { authClient } from "@/lib/auth-client";

export function ResetForm() {
  const sp = useSearchParams();
  const token = sp.get("token") ?? "";
  const linkError = sp.get("error");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [done, setDone] = useState(false);

  if (!token || linkError) {
    return (
      <p role="alert" className="border-2 border-fg p-3 font-mono text-sm flex gap-2">
        <span className="inv px-1 font-bold">ERR</span>
        <span>
          This reset link is invalid or expired.{" "}
          <Link href="/login" className="link">
            Request a new one
          </Link>
          .
        </span>
      </p>
    );
  }

  if (done) {
    return (
      <div className="grid gap-4">
        <p role="status" className="border-2 border-fg p-3 font-mono text-sm flex gap-2">
          <span className="inv px-1 font-bold">OK</span> Password updated. Other sessions were signed out.
        </p>
        <Link href="/login" className="btn btn-primary w-full !justify-between">
          <span>Sign in</span>
          <span aria-hidden="true">→</span>
        </Link>
      </div>
    );
  }

  async function onSubmit(e: React.FormEvent<HTMLFormElement>) {
    e.preventDefault();
    const fd = new FormData(e.currentTarget);
    const pw = String(fd.get("password") ?? "");
    if (pw !== String(fd.get("confirm") ?? "")) return setError("Passwords don't match");
    setError(null);
    setBusy(true);
    const { error } = await authClient.resetPassword({ newPassword: pw, token });
    setBusy(false);
    if (error) return setError(error.message ?? "Could not reset the password");
    setDone(true);
  }

  return (
    <form onSubmit={onSubmit} className="grid gap-3">
      <label className="grid gap-1">
        <span className="label">New password</span>
        <input className="input" name="password" type="password" required minLength={8} autoComplete="new-password" />
      </label>
      <label className="grid gap-1">
        <span className="label">Confirm</span>
        <input className="input" name="confirm" type="password" required minLength={8} autoComplete="new-password" />
      </label>
      <button type="submit" className="btn btn-primary w-full mt-1" disabled={busy}>
        {busy ? "Saving…" : "Set new password"}
      </button>
      {error && (
        <p role="alert" className="border-2 border-fg p-3 font-mono text-sm flex gap-2">
          <span className="inv px-1 font-bold">ERR</span> {error}
        </p>
      )}
    </form>
  );
}
