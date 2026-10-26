import Link from "next/link";
import { SiteHeader } from "@/components/site-chrome";

export default function NotFound() {
  return (
    <>
      <SiteHeader />
      <main id="main" className="flex-1 grid place-items-center px-4 py-20">
        <div className="panel max-w-xl w-full">
          <div className="panel-head inv">
            <span className="label">Error</span>
            <span className="font-mono text-xs">HTTP 404</span>
          </div>
          <div className="p-6 sm:p-8">
            <p className="font-mono font-extrabold text-[96px] sm:text-[140px] leading-none tracking-[-0.06em]">404</p>
            <h1 className="h-section text-3xl mt-2 mb-6">Nothing to count here.</h1>
            <div className="flex gap-3 flex-wrap">
              <Link href="/" className="btn btn-primary">
                Home
              </Link>
              <Link href="/dashboard" className="btn">
                Dashboard
              </Link>
            </div>
          </div>
        </div>
      </main>
    </>
  );
}
