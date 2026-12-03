import { AlertCircle, CheckCircle2 } from "lucide-react";

interface ErrorBannerProps {
  kind: "error" | "success";
  message: string;
}

export function ErrorBanner({ kind, message }: ErrorBannerProps) {
  if (!message) return null;
  const isErr = kind === "error";
  return (
    <div
      className={`flex items-start gap-2.5 rounded-lg border px-3.5 py-2.5 text-xs font-mono break-all ${
        isErr
          ? "border-red-200 bg-red-50 text-red-800"
          : "border-emerald-200 bg-emerald-50 text-emerald-800"
      }`}
    >
      {isErr ? (
        <AlertCircle className="mt-0.5 h-4 w-4 shrink-0 text-red-600" />
      ) : (
        <CheckCircle2 className="mt-0.5 h-4 w-4 shrink-0 text-emerald-600" />
      )}
      <span>{message}</span>
    </div>
  );
}
