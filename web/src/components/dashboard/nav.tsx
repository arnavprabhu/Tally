"use client";

import Link from "next/link";
import { usePathname } from "next/navigation";

const ITEMS = [
  { href: "/dashboard", label: "Overview", n: "01" },
  { href: "/dashboard/models", label: "Models", n: "02" },
  { href: "/dashboard/machines", label: "Machines", n: "03" },
  { href: "/dashboard/accounts", label: "Accounts", n: "04" },
  { href: "/dashboard/limits", label: "Limits", n: "05" },
  { href: "/dashboard/alerts", label: "Alerts", n: "06" },
  { href: "/dashboard/settings", label: "Settings", n: "07" },
];

function isActive(path: string, href: string) {
  return href === "/dashboard" ? path === href : path === href || path.startsWith(href + "/");
}

export function DashNav() {
  const path = usePathname();
  return (
    <nav aria-label="Dashboard">
      {/* desktop: vertical */}
      <ul className="hidden lg:block">
        {ITEMS.map((it) => {
          const active = isActive(path, it.href);
          return (
            <li key={it.href} className="border-b-2 border-fg">
              <Link
                href={it.href}
                aria-current={active ? "page" : undefined}
                className={`flex items-center gap-3 px-4 h-11 font-mono text-[13px] font-bold uppercase tracking-[0.08em] ${
                  active ? "inv" : "hover:bg-fg hover:text-bg"
                }`}
              >
                <span className={`text-[10px] ${active ? "" : "text-muted"}`}>{it.n}</span>
                {it.label}
                {active && (
                  <span className="ml-auto text-accent" aria-hidden="true">
                    ■
                  </span>
                )}
              </Link>
            </li>
          );
        })}
      </ul>
      {/* mobile: horizontal scroller */}
      <ul className="lg:hidden flex overflow-x-auto border-b-2 border-fg">
        {ITEMS.map((it) => {
          const active = isActive(path, it.href);
          return (
            <li key={it.href} className="border-r-2 border-fg last:border-r-0 shrink-0">
              <Link
                href={it.href}
                aria-current={active ? "page" : undefined}
                className={`flex items-center h-10 px-3 font-mono text-[12px] font-bold uppercase tracking-[0.08em] ${
                  active ? "inv" : ""
                }`}
              >
                {it.label}
              </Link>
            </li>
          );
        })}
      </ul>
    </nav>
  );
}
