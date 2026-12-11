import type { ReactNode } from "react";

interface PageHeaderProps {
  eyebrow?: string;
  title: string;
  description?: string;
  actions?: ReactNode;
  headingAs?: "h1" | "h2";
}

export function PageHeader({
  eyebrow,
  title,
  description,
  actions,
  headingAs = "h2",
}: PageHeaderProps) {
  const Heading = headingAs;
  return (
    <div className="flex flex-wrap items-start justify-between gap-4 border-b border-border pb-4">
      <div className="space-y-1 max-w-2xl">
        {eyebrow && (
          <div className="text-[11px] font-semibold uppercase tracking-[0.14em] text-accent-text">
            {eyebrow}
          </div>
        )}
        <Heading className="text-lg font-semibold tracking-tight text-foreground">
          {title}
        </Heading>
        {description && (
          <p className="text-xs text-muted-foreground leading-relaxed">{description}</p>
        )}
      </div>
      {actions && <div className="flex flex-wrap items-center gap-2">{actions}</div>}
    </div>
  );
}
