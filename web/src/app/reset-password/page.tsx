import type { Metadata } from "next";
import { NOINDEX } from "@/lib/seo";
import { Suspense } from "react";
import { SiteHeader } from "@/components/site-chrome";
import { ResetForm } from "./reset-form";

export const metadata: Metadata = { title: "Reset password", ...NOINDEX };

export default function ResetPasswordPage() {
  return (
    <>
      <SiteHeader />
      <main id="main" className="flex-1 grid place-items-center px-4 py-12 sm:py-20">
        <div className="w-full max-w-[460px]">
          <div className="panel">
            <div className="panel-head inv">
              <span className="label">Reset password</span>
              <span className="font-mono text-xs">TALLY/AUTH</span>
            </div>
            <div className="p-5 sm:p-7">
              <h1 className="h-display text-5xl mb-2">New password.</h1>
              <p className="text-muted mb-7">Pick something at least 8 characters long.</p>
              <Suspense fallback={<div className="skeleton h-28 border-2 border-fg" />}>
                <ResetForm />
              </Suspense>
            </div>
          </div>
        </div>
      </main>
    </>
  );
}
