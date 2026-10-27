import { Fragment } from "react";

/** Renders plain text with `inline code` spans (the only markup FAQ/copy strings use). */
export function RichText({ text }: { text: string }) {
  const parts = text.split(/(`[^`]+`)/g);
  return (
    <>
      {parts.map((part, i) =>
        part.startsWith("`") && part.endsWith("`") && part.length > 2 ? (
          <code key={i} className="kbd break-all">
            {part.slice(1, -1)}
          </code>
        ) : (
          <Fragment key={i}>{part}</Fragment>
        ),
      )}
    </>
  );
}

/** Same text with the backticks removed, for JSON-LD and meta tags. */
export function plainText(text: string): string {
  return text.replace(/`([^`]+)`/g, "$1");
}
