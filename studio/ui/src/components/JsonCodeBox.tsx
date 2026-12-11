import { useState } from "react";
import { Check, Copy, Download, Maximize2 } from "lucide-react";
import { Button } from "@/components/ui/button";
import {
  Sheet,
  SheetCloseIconButton,
  SheetContent,
  SheetDescription,
  SheetHeader,
  SheetTitle,
} from "@/components/ui/sheet";
import { downloadJsonFile } from "@/lib/api";
import { cn } from "@/lib/utils";

interface JsonCodeBoxProps {
  title: string;
  value: unknown;
  downloadName?: string;
  maxHeightClass?: string;
}

export function JsonCodeBox({
  title,
  value,
  downloadName,
  maxHeightClass = "max-h-96",
}: JsonCodeBoxProps) {
  const [copied, setCopied] = useState(false);
  const [expanded, setExpanded] = useState(false);
  const text = JSON.stringify(value, null, 2) ?? "";

  async function handleCopy() {
    try {
      await navigator.clipboard.writeText(text);
      setCopied(true);
      setTimeout(() => setCopied(false), 1200);
    } catch {
      // Clipboard may be restricted in non-HTTPS contexts
    }
  }

  return (
    <>
      <div className="overflow-hidden rounded-xl border border-border bg-code-bg text-code-fg">
        <div className="flex items-center justify-between gap-2 border-b border-white/10 px-3.5 py-2">
          <h3 className="text-xs font-semibold text-bone">{title}</h3>
          <div className="flex items-center gap-1">
            <Button
              type="button"
              variant="ghost"
              size="xs"
              onClick={handleCopy}
              className="text-graphite-300 hover:bg-white/10 hover:text-bone"
            >
              {copied ? <Check className="h-3.5 w-3.5 text-emerald-400" /> : <Copy className="h-3.5 w-3.5" />}
              {copied ? "Copied" : "Copy"}
            </Button>
            {downloadName && (
              <Button
                type="button"
                variant="ghost"
                size="xs"
                onClick={() => downloadJsonFile(downloadName, text)}
                className="text-graphite-300 hover:bg-white/10 hover:text-bone"
              >
                <Download className="h-3.5 w-3.5" />
                Download
              </Button>
            )}
            <Button
              type="button"
              variant="ghost"
              size="icon"
              aria-label={`Expand ${title}`}
              onClick={() => setExpanded(true)}
              className="h-7 w-7 text-graphite-300 hover:bg-white/10 hover:text-bone"
            >
              <Maximize2 className="h-3.5 w-3.5" />
            </Button>
          </div>
        </div>
        <pre className={cn(maxHeightClass, "overflow-auto p-3.5 font-mono text-xs leading-relaxed text-code-fg")}>
          {text}
        </pre>
      </div>

      <Sheet open={expanded} onOpenChange={setExpanded}>
        <SheetContent>
          <SheetHeader>
            <div>
              <SheetTitle>{title}</SheetTitle>
              <SheetDescription>Canonical JSON inspector</SheetDescription>
            </div>
            <div className="flex items-center gap-1.5">
              <Button type="button" variant="outline" size="xs" onClick={handleCopy}>
                {copied ? <Check className="h-3.5 w-3.5 text-emerald-500" /> : <Copy className="h-3.5 w-3.5" />}
                {copied ? "Copied" : "Copy"}
              </Button>
              {downloadName && (
                <Button type="button" variant="outline" size="xs" onClick={() => downloadJsonFile(downloadName, text)}>
                  <Download className="h-3.5 w-3.5" /> Download
                </Button>
              )}
              <SheetCloseIconButton label={`Close ${title}`} />
            </div>
          </SheetHeader>
          <pre className="flex-1 overflow-auto bg-code-bg p-5 font-mono text-xs leading-relaxed text-code-fg">
            {text}
          </pre>
        </SheetContent>
      </Sheet>
    </>
  );
}
