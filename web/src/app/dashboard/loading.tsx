export default function DashboardLoading() {
  return (
    <div aria-busy="true" aria-label="Loading">
      <div className="h-4 w-32 skeleton mb-3" />
      <div className="h-14 w-72 max-w-full skeleton border-2 border-fg mb-8" />
      <div className="grid grid-cols-2 xl:grid-cols-5 gap-[2px] bg-fg border-2 border-fg mb-6">
        {Array.from({ length: 5 }, (_, i) => (
          <div key={i} className="bg-bg h-28 p-4">
            <div className="h-3 w-20 skeleton mb-4" />
            <div className="h-9 w-28 skeleton" />
          </div>
        ))}
      </div>
      <div className="panel h-[340px] skeleton" />
      <p className="eyebrow mt-4">
        Loading<span className="blink">_</span>
      </p>
    </div>
  );
}
