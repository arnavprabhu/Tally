import Link from "next/link";
import { maybeUser } from "@/lib/data/auth";
import { Suspense } from "react";
import { Logo } from "./logo";
import { ThemeToggle } from "./theme-toggle";

async function AuthSlot() {
  const user = await maybeUser();
  return user ? (
    <Link href="/dashboard" className="btn btn-primary btn-sm">
      Dashboard →
    </Link>
  ) : (
    <Link href="/login" className="btn btn-primary btn-sm">
      Sign in
    </Link>
  );
}

export function SiteHeader() {
  return (
    <header className="rule-b bg-bg sticky top-0 z-30">
      <div className="mx-auto max-w-[1240px] px-4 sm:px-6 h-16 flex items-center justify-between gap-4">
        <Logo />
        <nav className="flex items-center gap-2 sm:gap-3" aria-label="Main">
          <Link href="/docs" className="label px-2 py-1 hover:bg-fg hover:text-bg hidden sm:inline-block">
            Docs
          </Link>
          <Link href="/docs#privacy" className="label px-2 py-1 hover:bg-fg hover:text-bg hidden md:inline-block">
            Privacy
          </Link>
          <ThemeToggle compact />
          <Suspense
            fallback={
              <Link href="/login" className="btn btn-primary btn-sm">
                Sign in
              </Link>
            }
          >
            <AuthSlot />
          </Suspense>
        </nav>
      </div>
    </header>
  );
}

export function SiteFooter() {
  return (
    <footer className="rule-t bg-bg mt-auto">
      <div className="mx-auto max-w-[1240px] px-4 sm:px-6 py-6 flex flex-col sm:flex-row gap-3 sm:items-center justify-between">
        <div className="flex items-center gap-3">
          <span className="label">Tally</span>
          <span className="eyebrow">Only numbers leave your machine.</span>
        </div>
        <nav className="flex gap-4 label" aria-label="Footer">
          <Link href="/docs" className="link">
            Docs
          </Link>
          <Link href="/docs#privacy" className="link">
            Privacy
          </Link>
          <Link href="/docs#providers" className="link">
            Providers
          </Link>
          <Link href="/login" className="link">
            Sign in
          </Link>
        </nav>
      </div>
    </footer>
  );
}
