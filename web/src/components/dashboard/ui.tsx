import type { ReactNode } from "react";
import Link from "next/link";
import { InstallSteps } from "../install-steps";

export function PageHeader({
  eyebrow,
  title,
  children,
}: {
  eyebrow?: string;
  title: string;
  children?: ReactNode;
}) {
  return (
    <div className="flex flex-col xl:flex-row xl:items-end justify-between gap-4 mb-6">
      <div>
        {eyebrow && <p className="eyebrow mb-2">{eyebrow}</p>}
        <h1 className="h-display text-[44px] sm:text-[60px]">{title}</h1>
      </div>
      {children && <div className="flex flex-wrap items-center gap-3">{children}</div>}
    </div>
  );
}

export function Panel({
  title,
  right,
  children,
  className = "",
  flush = false,
  id,
}: {
  title: ReactNode;
  right?: ReactNode;
  children: ReactNode;
  className?: string;
  flush?: boolean;
  id?: string;
}) {
  return (
    <section className={`panel min-w-0 ${className}`} id={id}>
      <div className="panel-head">
        <h2 className="label">{title}</h2>
        {right && <div className="flex items-center gap-2 flex-wrap justify-end">{right}</div>}
      </div>
      <div className={flush ? "" : "p-4"}>{children}</div>
    </section>
  );
}

export function EmptyState({
  title,
  children,
  action,
}: {
  title: string;
  children?: ReactNode;
  action?: ReactNode;
}) {
  return (
    <div className="hatch-faint border-2 border-dashed border-fg p-6 sm:p-8 text-center">
      <p className="h-section text-xl mb-2">{title}</p>
      {children && <div className="text-muted text-sm max-w-md mx-auto mb-4">{children}</div>}
      {action}
    </div>
  );
}

export function ConnectFirstMachine() {
  return (
    <section className="panel">
      <div className="panel-head inv">
        <span className="label">Getting started</span>
        <span className="font-mono text-xs">0 MACHINES</span>
      </div>
      <div className="grid lg:grid-cols-[1fr_1.2fr]">
        <div className="p-6 sm:p-10 lg:border-r-2 border-b-2 lg:border-b-0 border-fg">
          <h2 className="h-display text-5xl sm:text-6xl 2xl:text-7xl mb-5">
            Connect your
            <br />
            first machine.
          </h2>
          <p className="text-lg leading-snug max-w-md mb-6">
            Install the agent on any Mac or Linux box where you use Claude Code, Codex, Cursor, Gemini CLI and friends.
            Data shows up here after the first sync.
          </p>
          <p className="eyebrow">
            Waiting for a machine
            <span className="blink text-accent" aria-hidden="true">
              _
            </span>
          </p>
        </div>
        <div className="p-6 sm:p-10 grid gap-5 content-center">
          <InstallSteps />
          <p className="text-sm text-muted">
            Want to see what gets uploaded first? Run <code className="kbd">tally sync --dry-run</code>.{" "}
            <Link href="/docs" className="link">
              Full docs →
            </Link>
          </p>
        </div>
      </div>
    </section>
  );
}
