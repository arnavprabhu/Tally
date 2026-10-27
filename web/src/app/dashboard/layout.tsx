import type { Metadata } from "next";
import Link from "next/link";
import { Suspense } from "react";
import { maybeUser } from "@/lib/data/auth";
import { Logo } from "@/components/logo";
import { ThemeToggle } from "@/components/theme-toggle";
import { DashNav } from "@/components/dashboard/nav";
import { SignOutButton } from "@/components/sign-out-button";
import { NOINDEX } from "@/lib/seo";

export const metadata: Metadata = { ...NOINDEX };

async function UserBox() {
  const user = await maybeUser();
  if (!user) return null;
  return (
    <div className="grid gap-2">
      <div className="min-w-0">
        <p className="eyebrow">Signed in</p>
        <p className="font-mono text-xs truncate" title={user.email}>
          {user.email}
        </p>
      </div>
      <SignOutButton className="btn btn-sm w-full" />
    </div>
  );
}

export default function DashboardLayout({ children }: LayoutProps<"/dashboard">) {
  return (
    <div className="flex-1 grid grid-cols-1 lg:grid-cols-[236px_minmax(0,1fr)]">
      <aside className="bg-bg border-b-2 lg:border-b-0 lg:border-r-2 border-fg lg:sticky lg:top-0 lg:h-dvh flex flex-col z-20">
        <div className="h-16 px-4 flex items-center justify-between border-b-2 border-fg">
          <Logo href="/dashboard" />
          <div className="lg:hidden">
            <ThemeToggle compact />
          </div>
        </div>
        <DashNav />
        <div className="hidden lg:grid gap-4 mt-auto p-4 border-t-2 border-fg">
          <Suspense fallback={<div className="h-16 skeleton" />}>
            <UserBox />
          </Suspense>
          <div>
            <ThemeToggle compact />
          </div>
          <nav aria-label="Legal" className="flex flex-wrap gap-x-3 gap-y-1 font-mono text-[11px] uppercase tracking-wider text-muted">
            <Link href="/privacy" className="link">Privacy</Link>
            <Link href="/terms" className="link">Terms</Link>
            <Link href="/cookies" className="link">Cookies</Link>
          </nav>
        </div>
      </aside>
      <main id="main" className="min-w-0 px-4 sm:px-6 lg:px-8 py-6 lg:py-8">
        {children}
      </main>
    </div>
  );
}
