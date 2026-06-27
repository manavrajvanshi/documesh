import { useQuery } from "@tanstack/react-query";
import { useEffect, useState } from "react";
import { Link } from "react-router-dom";
import { LayoutDashboard } from "lucide-react";
import { api } from "@/api/client";
import type { Plan, StatsResponse } from "@/api/types";
import { PageHeader } from "@/components/PageHeader";
import { PlanUsageCard } from "@/components/PlanUsageCard";
import { QueryState } from "@/components/QueryState";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { eggsEnabled } from "@/copy/messages";
import { formatBytes } from "@/lib/format";

export function UsagePage() {
  const [confetti, setConfetti] = useState(false);
  const stats = useQuery({
    queryKey: ["stats"],
    queryFn: () => api<StatsResponse>("/users/me/stats")
  });
  const plan = useQuery({
    queryKey: ["plan"],
    queryFn: () => api<Plan>("/users/me/plan")
  });

  useEffect(() => {
    if (!eggsEnabled) return;
    const sequence = ["ArrowUp", "ArrowUp", "ArrowDown", "ArrowDown", "ArrowLeft", "ArrowRight", "ArrowLeft", "ArrowRight", "b", "a"];
    const seen: string[] = [];
    const onKey = (event: KeyboardEvent) => {
      seen.push(event.key);
      if (seen.length > sequence.length) seen.shift();
      if (sequence.every((key, index) => seen[index] === key)) {
        setConfetti(true);
        setTimeout(() => setConfetti(false), 3000);
      }
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, []);

  return (
    <section>
      <PageHeader title="Usage & Dashboard" description="Plan limits, usage stats, and corpus insights." icon={LayoutDashboard} />
      {eggsEnabled && confetti && (
        <div className="mb-4 rounded-xl border border-yellow-300 bg-yellow-50 px-4 py-3 font-semibold text-yellow-900">
          You unlocked Premium vibes. Not really. Upgrade on /billing.
        </div>
      )}
      <div className="grid gap-4 md:grid-cols-2 lg:grid-cols-3">
        <QueryState isLoading={plan.isLoading} isError={plan.isError}>
          {plan.data && <PlanUsageCard plan={plan.data} />}
        </QueryState>

        <Card className="shadow-sm">
          <CardHeader className="pb-2">
            <CardTitle className="text-base">Usage</CardTitle>
          </CardHeader>
          <CardContent>
            <QueryState isLoading={stats.isLoading} isError={stats.isError}>
              {stats.data && (
                <dl className="space-y-2 text-sm">
                  <div className="flex justify-between">
                    <dt className="text-muted-foreground">Total documents</dt>
                    <dd className="font-medium">{stats.data.documents?.upload_count ?? 0}</dd>
                  </div>
                  <div className="flex justify-between">
                    <dt className="text-muted-foreground">Billing period</dt>
                    <dd className="font-medium">{stats.data.usage?.period ?? "—"}</dd>
                  </div>
                  <div className="flex justify-between">
                    <dt className="text-muted-foreground">Uploads (period)</dt>
                    <dd className="font-medium">{stats.data.usage?.uploads_count ?? 0}</dd>
                  </div>
                  <div className="flex justify-between">
                    <dt className="text-muted-foreground">Searches (period)</dt>
                    <dd className="font-medium">{stats.data.usage?.search_count ?? 0}</dd>
                  </div>
                  <div className="flex justify-between">
                    <dt className="text-muted-foreground">LLM tokens</dt>
                    <dd className="font-medium">{(stats.data.usage?.llm_tokens ?? 0).toLocaleString()}</dd>
                  </div>
                </dl>
              )}
            </QueryState>
          </CardContent>
        </Card>

        <Card className="shadow-sm">
          <CardHeader className="pb-2">
            <CardTitle className="text-base">Next step</CardTitle>
          </CardHeader>
          <CardContent>
            <p className="text-sm text-muted-foreground">
              Upload a PDF, image, or doc to start building your searchable corpus.
            </p>
          </CardContent>
        </Card>
      </div>

      <div className="mt-4 grid gap-4 md:grid-cols-2">
        <Card className="shadow-sm">
          <CardHeader className="pb-2">
            <CardTitle className="text-base">Largest documents</CardTitle>
          </CardHeader>
          <CardContent>
            <QueryState isLoading={stats.isLoading} isError={stats.isError}>
              {stats.data && (stats.data.documents?.largest_docs?.length ?? 0) > 0 ? (
                <Table>
                  <TableHeader>
                    <TableRow>
                      <TableHead>Filename</TableHead>
                      <TableHead className="text-right">Size</TableHead>
                    </TableRow>
                  </TableHeader>
                  <TableBody>
                    {stats.data.documents?.largest_docs?.map((doc) => (
                      <TableRow key={doc.id}>
                        <TableCell>
                          <Link to={`/documents/${doc.id}`} className="font-medium hover:underline">
                            {doc.filename}
                          </Link>
                        </TableCell>
                        <TableCell className="text-right">{formatBytes(doc.size_bytes)}</TableCell>
                      </TableRow>
                    ))}
                  </TableBody>
                </Table>
              ) : (
                <p className="text-sm text-muted-foreground">No documents yet.</p>
              )}
            </QueryState>
          </CardContent>
        </Card>

        <Card className="shadow-sm">
          <CardHeader className="pb-2">
            <CardTitle className="text-base">Most searched</CardTitle>
          </CardHeader>
          <CardContent>
            <QueryState isLoading={stats.isLoading} isError={stats.isError}>
              {stats.data && (stats.data.documents?.most_searched?.length ?? 0) > 0 ? (
                <Table>
                  <TableHeader>
                    <TableRow>
                      <TableHead>Query</TableHead>
                      <TableHead className="text-right">Count</TableHead>
                    </TableRow>
                  </TableHeader>
                  <TableBody>
                    {stats.data.documents?.most_searched?.map((item) => (
                      <TableRow key={item.query}>
                        <TableCell className="font-medium">{item.query}</TableCell>
                        <TableCell className="text-right">{item.count}</TableCell>
                      </TableRow>
                    ))}
                  </TableBody>
                </Table>
              ) : (
                <p className="text-sm text-muted-foreground">No search history yet.</p>
              )}
            </QueryState>
          </CardContent>
        </Card>
      </div>
    </section>
  );
}
