import { useState, type ReactNode } from "react";
import { Check, Copy } from "lucide-react";
import { Button } from "@/components/ui/button";
import { cn } from "@/lib/utils";

interface CodePanelProps {
  title?: string;
  badge?: ReactNode;
  code: string;
  maxHeightClassName?: string;
  className?: string;
}

export function CodePanel({
  title,
  badge,
  code,
  maxHeightClassName = "max-h-72",
  className,
}: CodePanelProps) {
  const [copied, setCopied] = useState(false);

  function copyCode() {
    if (navigator.clipboard) {
      void navigator.clipboard.writeText(code);
    }
    setCopied(true);
    setTimeout(() => setCopied(false), 1600);
  }

  return (
    <div className={cn("overflow-hidden rounded-xl border border-border bg-code-bg text-code-fg", className)}>
      {(title || badge) && (
        <div className="flex items-center justify-between gap-2 border-b border-white/10 px-3.5 py-2">
          <div className="flex items-center gap-2">
            {title && <span className="text-xs font-semibold text-bone">{title}</span>}
            {badge}
          </div>
          <Button
            type="button"
            variant="ghost"
            size="xs"
            onClick={copyCode}
            className="text-graphite-300 hover:bg-white/10 hover:text-bone"
          >
            {copied ? <Check className="h-3 w-3 text-emerald-400" /> : <Copy className="h-3 w-3" />}
            {copied ? "Copied" : "Copy"}
          </Button>
        </div>
      )}
      <pre className={cn("overflow-auto p-3.5 font-mono text-xs leading-relaxed text-code-fg", maxHeightClassName)}>
        {code}
      </pre>
    </div>
  );
}
