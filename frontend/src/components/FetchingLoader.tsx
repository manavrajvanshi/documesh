import { useEffect, useState } from "react";
import { cn } from "@/lib/utils";

const defaultMessages = [
  "Fetching…",
  "Sniffing out documents…",
  "Herding bytes…",
  "Chasing the data stick…",
  "Digging through the corpus…"
];

type FetchingLoaderProps = {
  label?: string;
  messages?: string[];
  className?: string;
  compact?: boolean;
};

export function FetchingLoader({
  label,
  messages = defaultMessages,
  className,
  compact = false
}: FetchingLoaderProps) {
  const [index, setIndex] = useState(0);

  useEffect(() => {
    const timer = window.setInterval(() => {
      setIndex((current) => (current + 1) % messages.length);
    }, 1800);
    return () => window.clearInterval(timer);
  }, [messages.length]);

  const text = label ?? messages[index];

  return (
    <div
      className={cn(
        "flex items-center gap-3 rounded-xl border border-dashed border-primary/30 bg-primary/5",
        compact ? "px-3 py-2" : "px-4 py-5",
        className
      )}
      role="status"
      aria-live="polite"
    >
      <div className={cn("fetch-dog-track shrink-0", compact ? "w-14" : "w-20")}>
        <span className="fetch-dog" aria-hidden="true">
          🐕
        </span>
      </div>
      <div className="min-w-0">
        <p className={cn("font-medium text-foreground", compact ? "text-sm" : "text-base")}>{text}</p>
        {!compact && !label && (
          <p className="text-xs text-muted-foreground">Good boy is on the case.</p>
        )}
      </div>
    </div>
  );
}
