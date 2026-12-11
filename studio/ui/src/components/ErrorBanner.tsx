import { AlertCircle, CheckCircle2 } from "lucide-react";
import { Alert } from "@/components/ui/alert";

interface ErrorBannerProps {
  kind: "error" | "success";
  message: string;
}

export function ErrorBanner({ kind, message }: ErrorBannerProps) {
  if (!message) return null;
  const isErr = kind === "error";
  return (
    <Alert variant={isErr ? "destructive" : "success"} className="font-mono break-all justify-start">
      {isErr ? (
        <AlertCircle className="mt-0.5 h-4 w-4 shrink-0" />
      ) : (
        <CheckCircle2 className="mt-0.5 h-4 w-4 shrink-0" />
      )}
      <span>{message}</span>
    </Alert>
  );
}
