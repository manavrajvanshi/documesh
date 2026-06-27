import { Badge } from "@/components/ui/badge";
import type { DocumentStatus, TenantStatus } from "@/api/types";

type StatusValue = DocumentStatus | TenantStatus | string;

const variantMap: Record<string, "default" | "secondary" | "destructive" | "outline"> = {
  ready: "default",
  active: "default",
  premium: "default",
  pending: "secondary",
  processing: "secondary",
  provisioning: "secondary",
  migrating: "secondary",
  shared: "outline",
  free: "outline",
  failed: "destructive",
  dedicated: "default"
};

export function StatusBadge({ status }: { status: StatusValue }) {
  const variant = variantMap[status] ?? "secondary";
  return (
    <Badge variant={variant} className="capitalize">
      {status}
    </Badge>
  );
}
