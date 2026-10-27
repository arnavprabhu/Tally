import Link from "next/link";
import { maybeUser } from "@/lib/data/auth";
import { Suspense } from "react";
import { LEGAL } from "@/lib/legal";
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
          <Link href="/providers" className="label px-2 py-1 hover:bg-fg hover:text-bg hidden sm:inline-block">
            Providers
          </Link>
          <Link href="/docs" className="label px-2 py-1 hover:bg-fg hover:text-bg hidden sm:inline-block">
            Docs
          </Link>
          <Link href="/guides" className="label px-2 py-1 hover:bg-fg hover:text-bg hidden md:inline-block">
            Guides
          </Link>
          <Link href="/privacy" className="label px-2 py-1 hover:bg-fg hover:text-bg hidden lg:inline-block">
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
          <span className="eyebrow">Prompts, code and keys never leave your machine.</span>
        </div>
        <nav className="flex flex-wrap gap-x-4 gap-y-2 label" aria-label="Footer">
          <Link href="/docs" className="link">
            Docs
          </Link>
          <Link href="/providers" className="link">
            Providers
          </Link>
          <Link href="/how-it-works" className="link">
            How it works
          </Link>
          <Link href="/compare" className="link">
            Compare
          </Link>
          <Link href="/about" className="link">
            About
          </Link>
          <Link href="/guides" className="link">
            Guides
          </Link>
          <Link href="/privacy" className="link">
            Privacy
          </Link>
          <Link href="/terms" className="link">
            Terms
          </Link>
          <Link href="/cookies" className="link">
            Cookies
          </Link>
          <Link href="/open-source" className="link">
            Open source
          </Link>
          <a href={`mailto:${LEGAL.email}`} className="link">
            Contact
          </a>
        </nav>
      </div>
    </footer>
  );
}
