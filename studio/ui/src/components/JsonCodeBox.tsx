import { useState } from "react";
import { Check, Copy, Download } from "lucide-react";
import { downloadJsonFile } from "../lib/api";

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
    <div className="flex flex-col gap-2">
      <div className="flex items-center justify-between gap-2">
        <h3 className="text-sm font-semibold text-slate-900">{title}</h3>
        <div className="flex items-center gap-1.5">
          <button
            type="button"
            onClick={handleCopy}
            className="inline-flex items-center gap-1 rounded-md border border-slate-200 bg-white px-2.5 py-1 text-xs font-medium text-slate-700 hover:bg-slate-50"
          >
            {copied ? <Check className="h-3.5 w-3.5 text-emerald-600" /> : <Copy className="h-3.5 w-3.5" />}
            {copied ? "Copied" : "Copy"}
          </button>
          {downloadName && (
            <button
              type="button"
              onClick={() => downloadJsonFile(downloadName, text)}
              className="inline-flex items-center gap-1 rounded-md border border-slate-200 bg-white px-2.5 py-1 text-xs font-medium text-slate-700 hover:bg-slate-50"
            >
              <Download className="h-3.5 w-3.5" />
              Download
            </button>
          )}
        </div>
      </div>
      <pre
        className={`${maxHeightClass} overflow-auto rounded-lg bg-slate-900 p-3.5 text-xs leading-relaxed text-slate-100 font-mono`}
      >
        {text}
      </pre>
    </div>
  );
}
