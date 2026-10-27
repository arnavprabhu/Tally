import { CopyButton } from "./copy-button";

export function appUrl(): string {
  return (process.env.NEXT_PUBLIC_APP_URL || "http://localhost:3000").replace(/\/+$/, "");
}

export function installCommand(): string {
  return `curl -fsSL ${appUrl()}/install.sh | sh`;
}

/** Two-step terminal block: install, then log in. */
export function InstallSteps({ compact = false }: { compact?: boolean }) {
  const steps = [
    { n: "01", cmd: installCommand(), note: "Install the agent (macOS · Linux)" },
    { n: "02", cmd: "tally login", note: "Approve this machine in your browser" },
    { n: "03", cmd: "tally service install", note: "Run in the background, sync every 5 min" },
  ];
  const shown = compact ? steps.slice(0, 2) : steps;
  return (
    <ol className="panel-flat divide-y-2 divide-fg">
      {shown.map((s) => (
        <li key={s.n} className="grid grid-cols-[44px_1fr] items-stretch">
          <div className="inv flex items-center justify-center font-mono text-xs font-bold">{s.n}</div>
          <div className="min-w-0">
            <div className="flex items-center gap-2 px-3 py-2">
              <code className="font-mono text-[13px] sm:text-sm flex-1 min-w-0 overflow-x-auto whitespace-nowrap py-1">
                <span aria-hidden="true" className="text-accent font-bold select-none">
                  ${" "}
                </span>
                {s.cmd}
              </code>
              <CopyButton text={s.cmd} />
            </div>
            <div className="eyebrow px-3 pb-2 -mt-1">{s.note}</div>
          </div>
        </li>
      ))}
    </ol>
  );
}
