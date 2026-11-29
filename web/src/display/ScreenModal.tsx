import { useEffect, useRef, useState } from "react";
import Markdown, { type Components, type ExtraProps } from "react-markdown";
import remarkGfm from "remark-gfm";
import type { ScreenCard } from "../types";
import { screenImageUrl } from "../api";

interface Props {
  card: ScreenCard;
  onClose: () => void;
}

type Element = NonNullable<ExtraProps["node"]>;
type ElementContent = Element["children"][number];

// A list this long made only of short items (ingredients, supplies) reads
// better in columns on a wide screen.
const COLUMN_MIN_ITEMS = 6;
const COLUMN_MAX_ITEM_CHARS = 48;

function textOf(node: ElementContent): string {
  if (node.type === "text") return node.value;
  if (node.type === "element") return node.children.map(textOf).join("");
  return "";
}

function isShortItemList(node: Element | undefined): boolean {
  const items = (node?.children ?? []).filter(
    (c): c is Element => c.type === "element" && c.tagName === "li",
  );
  return (
    items.length >= COLUMN_MIN_ITEMS &&
    items.every((li) => textOf(li).trim().length <= COLUMN_MAX_ITEM_CHARS)
  );
}

function CardImage({ src, alt }: { src: string; alt: string }) {
  const [failed, setFailed] = useState(false);
  if (failed) return null;
  return (
    <img
      className="screen-image"
      src={screenImageUrl(src)}
      alt={alt}
      loading="lazy"
      onError={() => setFailed(true)}
    />
  );
}

const COMPONENTS: Components = {
  // The display is a kiosk: following a link would leave the wall calendar.
  a: ({ children }) => <span className="screen-link">{children}</span>,
  img: ({ src, alt }) =>
    typeof src === "string" && /^https?:\/\//i.test(src) ? (
      <CardImage src={src} alt={alt ?? ""} />
    ) : null,
  table: ({ children }) => (
    <div className="screen-table-wrap">
      <table>{children}</table>
    </div>
  ),
  ul: ({ node, children }) => (
    <ul className={isShortItemList(node) ? "screen-list-columns" : undefined}>{children}</ul>
  ),
};

function hostname(source: string | undefined): string | null {
  if (!source) return null;
  try {
    return new URL(source).hostname.replace(/^www\./, "") || null;
  } catch {
    return null;
  }
}

export default function ScreenModal({ card, onClose }: Props) {
  // Kept in a ref so the document listener survives the parent re-rendering
  // with a new handler on every live frame.
  const onCloseRef = useRef(onClose);
  onCloseRef.current = onClose;
  const closeRef = useRef<HTMLButtonElement>(null);

  useEffect(() => {
    closeRef.current?.focus();
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape") onCloseRef.current();
    };
    document.addEventListener("keydown", onKey);
    return () => document.removeEventListener("keydown", onKey);
  }, []);

  const host = hostname(card.source);

  return (
    <div className="modal-backdrop screen-backdrop">
      <div className="modal screen-modal" role="dialog" aria-modal="true" aria-label={card.title}>
        <div className="modal-header screen-header">
          <h2>{card.title}</h2>
          <button
            ref={closeRef}
            type="button"
            className="close-btn screen-close"
            aria-label="Close"
            onClick={onClose}
          >
            ×
          </button>
        </div>
        <div className="screen-body">
          <Markdown remarkPlugins={[remarkGfm]} components={COMPONENTS}>
            {card.markdown}
          </Markdown>
        </div>
        {host && <div className="screen-footer">Source: {host}</div>}
      </div>
    </div>
  );
}
