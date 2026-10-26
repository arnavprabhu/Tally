"use client";

export default function DashboardError({ error, retry }: { error: Error & { digest?: string }; retry: () => void }) {
  return (
    <div className="panel max-w-2xl">
      <div className="panel-head inv">
        <span className="label">Something broke</span>
        <span className="font-mono text-xs">{error.digest ? `#${error.digest}` : "ERROR"}</span>
      </div>
      <div className="p-6 grid gap-4">
        <h1 className="h-section text-3xl">Couldn&apos;t load this page.</h1>
        <p className="font-mono text-sm text-muted break-all">{error.message || "Unknown error"}</p>
        <div>
          <button type="button" className="btn btn-primary" onClick={() => retry()}>
            Retry
          </button>
        </div>
      </div>
    </div>
  );
}
