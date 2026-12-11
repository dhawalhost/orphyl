import { Badge, type BadgeProps } from "@/components/ui/badge";

interface VersionBadgeProps {
  version: string;
  suffix?: string;
  variant?: BadgeProps["variant"];
  className?: string;
}

export function VersionBadge({
  version,
  suffix,
  variant = "mono",
  className,
}: VersionBadgeProps) {
  return (
    <Badge variant={variant} className={className}>
      {version}
      {suffix ? ` · ${suffix}` : ""}
    </Badge>
  );
}
