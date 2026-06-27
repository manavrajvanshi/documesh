import { useParams } from "react-router-dom";
import { useQuery } from "@tanstack/react-query";
import { FileText } from "lucide-react";
import { api } from "@/api/client";
import type { Document, RedactionSession } from "@/api/types";
import { KeyValueGrid } from "@/components/KeyValueGrid";
import { PageHeader } from "@/components/PageHeader";
import { QueryState } from "@/components/QueryState";
import { StatusBadge } from "@/components/StatusBadge";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { formatBytes, formatDate } from "@/lib/format";

function extractedItems(data: Record<string, unknown>) {
  return Object.entries(data).map(([key, value]) => ({
    label: key,
    value: typeof value === "object" && value !== null ? JSON.stringify(value) : String(value)
  }));
}

export function DocumentPage() {
  const { id } = useParams();
  const doc = useQuery({
    queryKey: ["document", id],
    queryFn: () => api<Document>(`/documents/${id}`),
    enabled: Boolean(id)
  });
  const redaction = useQuery({
    queryKey: ["redaction", id],
    queryFn: () => api<RedactionSession>(`/documents/${id}/redaction`),
    enabled: Boolean(id)
  });

  const regions = redaction.data?.regions ?? [];

  return (
    <section>
      <PageHeader
        title={doc.data?.filename ?? "Document"}
        description="Metadata and redaction regions."
        icon={FileText}
      />
      <div className="grid gap-4 md:grid-cols-2">
        <Card className="shadow-sm">
          <CardHeader className="pb-2">
            <CardTitle className="text-base">Metadata</CardTitle>
          </CardHeader>
          <CardContent>
            <QueryState isLoading={doc.isLoading} isError={doc.isError}>
              {doc.data && (
                <KeyValueGrid
                  items={[
                    { label: "Filename", value: doc.data.filename },
                    { label: "MIME type", value: doc.data.mime_type },
                    { label: "Size", value: formatBytes(doc.data.size_bytes) },
                    { label: "Status", value: <StatusBadge status={doc.data.status} /> },
                    { label: "Created", value: formatDate(doc.data.created_at) },
                    { label: "ID", value: doc.data.id }
                  ]}
                />
              )}
            </QueryState>
          </CardContent>
        </Card>

        {doc.data?.extracted_json && Object.keys(doc.data.extracted_json).length > 0 && (
          <Card className="shadow-sm md:col-span-2">
            <CardHeader className="pb-2">
              <CardTitle className="text-base">Extracted data</CardTitle>
            </CardHeader>
            <CardContent>
              <KeyValueGrid items={extractedItems(doc.data.extracted_json)} />
            </CardContent>
          </Card>
        )}

        <Card className="shadow-sm md:col-span-2" data-testid="RedactOrDieTrying">
          <CardHeader className="pb-2">
            <CardTitle className="text-base">Redaction</CardTitle>
          </CardHeader>
          <CardContent>
            <p className="mb-4 text-sm text-muted-foreground">
              Draw regions in the production editor; this scaffold persists region data.
            </p>
            <QueryState isLoading={redaction.isLoading} isError={redaction.isError}>
              {regions.length > 0 ? (
                <Table>
                  <TableHeader>
                    <TableRow>
                      <TableHead>Page</TableHead>
                      <TableHead>X</TableHead>
                      <TableHead>Y</TableHead>
                      <TableHead>Width</TableHead>
                      <TableHead>Height</TableHead>
                    </TableRow>
                  </TableHeader>
                  <TableBody>
                    {regions.map((region, index) => (
                      <TableRow key={index}>
                        <TableCell>{region.page}</TableCell>
                        <TableCell>{region.x}</TableCell>
                        <TableCell>{region.y}</TableCell>
                        <TableCell>{region.width}</TableCell>
                        <TableCell>{region.height}</TableCell>
                      </TableRow>
                    ))}
                  </TableBody>
                </Table>
              ) : (
                <p className="text-sm text-muted-foreground">No redaction regions defined.</p>
              )}
            </QueryState>
          </CardContent>
        </Card>
      </div>
    </section>
  );
}
