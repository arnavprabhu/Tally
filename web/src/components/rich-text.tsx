import Link from "next/link";
import { Fragment } from "react";

/**
 * Renders plain text with the two bits of markup copy strings use: `inline code` and
 * internal links written as [text](/path). Anything else is shown literally.
 */
export function RichText({ text }: { text: string }) {
  const parts = text.split(/(`[^`]+`|\[[^\]]+\]\(\/[^)\s]*\))/g);
  return (
    <>
      {parts.map((part, i) => {
        if (part.startsWith("`") && part.endsWith("`") && part.length > 2) {
          return (
            <code key={i} className="kbd break-all">
              {part.slice(1, -1)}
            </code>
          );
        }
        const link = part.match(/^\[([^\]]+)\]\((\/[^)\s]*)\)$/);
        if (link) {
          return (
            <Link key={i} href={link[2]} className="link">
              {link[1]}
            </Link>
          );
        }
        return <Fragment key={i}>{part}</Fragment>;
      })}
    </>
  );
}

/** Same text with the markup removed, for JSON-LD and meta tags. */
export function plainText(text: string): string {
  return text.replace(/`([^`]+)`/g, "$1").replace(/\[([^\]]+)\]\(\/[^)\s]*\)/g, "$1");
}
