import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { CreditCard, Crown, Loader2 } from "lucide-react";
import { api } from "@/api/client";
import type { Plan, Tenant } from "@/api/types";
import { KeyValueGrid } from "@/components/KeyValueGrid";
import { PageHeader } from "@/components/PageHeader";
import { PlanUsageCard } from "@/components/PlanUsageCard";
import { QueryState } from "@/components/QueryState";
import { StatusBadge } from "@/components/StatusBadge";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import { copy } from "@/copy/messages";

export function BillingPage() {
  const queryClient = useQueryClient();
  const plan = useQuery({
    queryKey: ["plan"],
    queryFn: () => api<Plan>("/users/me/plan")
  });
  const tenant = useQuery({
    queryKey: ["tenant"],
    queryFn: () => api<Tenant>("/users/me/tenant")
  });
  const upgrade = useMutation({
    mutationFn: () => api("/billing/upgrade", { method: "POST" }),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ["plan"] });
      queryClient.invalidateQueries({ queryKey: ["tenant"] });
    }
  });

  return (
    <section>
      <PageHeader title="Billing" description="Plan limits and tenant infrastructure." icon={CreditCard} />
      <div className="grid gap-4 md:grid-cols-2">
        <QueryState isLoading={plan.isLoading} isError={plan.isError}>
          {plan.data && <PlanUsageCard plan={plan.data} />}
        </QueryState>

        <Card className="shadow-sm">
          <CardHeader className="pb-2">
            <CardTitle className="text-base">Tenant</CardTitle>
          </CardHeader>
          <CardContent>
            <QueryState isLoading={tenant.isLoading} isError={tenant.isError}>
              {tenant.data && (
                <KeyValueGrid
                  items={[
                    { label: "Tenant ID", value: tenant.data.tenant_id },
                    { label: "Tier", value: <StatusBadge status={tenant.data.tier} /> },
                    { label: "Status", value: <StatusBadge status={tenant.data.status} /> },
                    { label: "Storage bucket", value: tenant.data.bucket }
                  ]}
                />
              )}
            </QueryState>
          </CardContent>
        </Card>
      </div>

      {plan.data?.plan === "premium" ? (
        <Card className="mt-4 border-emerald-200 bg-gradient-to-br from-emerald-50 to-teal-50 shadow-sm dark:border-emerald-900/40 dark:from-emerald-950/40 dark:to-teal-950/40">
          <CardHeader className="pb-2">
            <CardTitle className="flex items-center gap-2 text-base">
              <Crown className="size-4 text-emerald-600 dark:text-emerald-400" />
              {copy.premiumAlreadyTitle}
            </CardTitle>
          </CardHeader>
          <CardContent className="space-y-4">
            <p className="text-sm text-muted-foreground">{copy.premiumAlreadyMessage}</p>
            <Button variant="secondary" disabled className="gap-2">
              <Crown className="size-4" />
              {copy.premiumAlreadyButton}
            </Button>
          </CardContent>
        </Card>
      ) : (
        <Card className="mt-4 border-amber-200 bg-gradient-to-br from-amber-50 to-orange-50 shadow-sm">
          <CardHeader className="pb-2">
            <CardTitle className="flex items-center gap-2 text-base">
              <Crown className="size-4 text-amber-600" />
              {copy.premiumRequired}
            </CardTitle>
          </CardHeader>
          <CardContent className="space-y-4">
            <p className="text-sm text-muted-foreground">
              Premium provisions a dedicated data plane with its own DB indexes and storage bucket.
            </p>
            <Button onClick={() => upgrade.mutate()} disabled={upgrade.isPending} className="gap-2">
              {upgrade.isPending ? (
                <Loader2 className="size-4 animate-spin" />
              ) : (
                <Crown className="size-4" />
              )}
              {upgrade.isPending ? "Upgrading…" : "Upgrade to premium"}
            </Button>
          </CardContent>
        </Card>
      )}
    </section>
  );
}
