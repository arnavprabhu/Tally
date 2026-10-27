import type { Metadata } from "next";
import { maybeUser } from "@/lib/data/auth";
import Link from "next/link";
import { redirect } from "next/navigation";
import { Suspense } from "react";
import { enabledSocialProviders } from "@/lib/auth";
import { SiteHeader } from "@/components/site-chrome";
import { LoginForm } from "./login-form";

export const metadata: Metadata = { title: "Sign in" };

function safeNext(v: string | string[] | undefined): string {
  const s = Array.isArray(v) ? v[0] : v;
  if (!s || !s.startsWith("/") || s.startsWith("//") || s.startsWith("/\\")) return "/dashboard";
  return s;
}

async function LoginInner({ searchParams }: { searchParams: PageProps<"/login">["searchParams"] }) {
  const sp = await searchParams;
  const next = safeNext(sp.next);
  const user = await maybeUser();
  if (user) redirect(next);
  const isDevice = next.startsWith("/device");
  const linkError = Boolean(sp.error);
  return (
    <>
      {isDevice && (
        <p className="border-2 border-fg p-3 font-mono text-sm mb-6">
          <span className="inv px-1 font-bold mr-2">CLI</span>
          Sign in to approve the machine running <code>tally login</code>.
        </p>
      )}
      {linkError && (
        <p role="alert" className="border-2 border-fg p-3 font-mono text-sm mb-6 flex gap-2">
          <span className="inv px-1 font-bold">ERR</span> That link is invalid or expired. Request a new one.
        </p>
      )}
      <LoginForm providers={enabledSocialProviders} next={next} />
    </>
  );
}

export default function LoginPage({ searchParams }: PageProps<"/login">) {
  return (
    <>
      <SiteHeader />
      <main id="main" className="flex-1 grid place-items-center px-4 py-12 sm:py-20">
        <div className="w-full max-w-[460px]">
          <div className="panel">
            <div className="panel-head inv">
              <span className="label">Sign in</span>
              <span className="font-mono text-xs">TALLY/AUTH</span>
            </div>
            <div className="p-5 sm:p-7">
              <h1 className="h-display text-5xl mb-2">Welcome.</h1>
              <p className="text-muted mb-7">One account for every machine and every AI account you use.</p>
              <Suspense fallback={<div className="skeleton h-28 border-2 border-fg" />}>
                <LoginInner searchParams={searchParams} />
              </Suspense>
            </div>
          </div>
          <p className="text-sm mt-6 text-center text-muted">
            By continuing, you agree to the{" "}
            <Link href="/terms" className="link">
              Terms of Service
            </Link>{" "}
            and acknowledge the{" "}
            <Link href="/privacy" className="link">
              Privacy Policy
            </Link>
            .
          </p>
        </div>
      </main>
    </>
  );
}
