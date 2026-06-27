import type { Plan } from "@/api/types";
import { usagePercent } from "@/lib/format";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import { Progress } from "@/components/ui/progress";
import { StatusBadge } from "@/components/StatusBadge";

type PlanUsageCardProps = {
  plan: Plan;
};

export function PlanUsageCard({ plan }: PlanUsageCardProps) {
  return (
    <Card className="shadow-sm">
      <CardHeader className="pb-2">
        <CardTitle className="flex items-center gap-2 text-base">
          Plan <StatusBadge status={plan.plan} />
        </CardTitle>
      </CardHeader>
      <CardContent className="space-y-4">
        <div className="space-y-2">
          <div className="flex justify-between text-sm">
            <span className="text-muted-foreground">Uploads this month</span>
            <span className="font-medium">
              {plan.uploads_this_month} / {plan.max_uploads_per_month}
            </span>
          </div>
          <Progress value={usagePercent(plan.uploads_this_month, plan.max_uploads_per_month)} />
        </div>
        <div className="space-y-2">
          <div className="flex justify-between text-sm">
            <span className="text-muted-foreground">Searches this month</span>
            <span className="font-medium">
              {plan.searches_this_month} / {plan.max_searches_per_month}
            </span>
          </div>
          <Progress value={usagePercent(plan.searches_this_month, plan.max_searches_per_month)} />
        </div>
      </CardContent>
    </Card>
  );
}
