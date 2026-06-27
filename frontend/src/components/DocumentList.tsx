import { useQuery } from "@tanstack/react-query";
import { Link } from "react-router-dom";
import { api } from "@/api/client";
import type { PaginatedDocuments } from "@/api/types";
import { FetchingLoader } from "@/components/FetchingLoader";
import { QueryState } from "@/components/QueryState";
import { StatusBadge } from "@/components/StatusBadge";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { copy } from "@/copy/messages";
import { formatBytes, formatDate } from "@/lib/format";

export function DocumentList() {
  const docs = useQuery({
    queryKey: ["documents"],
    queryFn: () => api<PaginatedDocuments>("/documents")
  });
  const rows = docs.data?.data ?? [];

  if (docs.isLoading) {
    return <FetchingLoader label="Fetching your documents…" />;
  }

  return (
    <QueryState isLoading={false} isError={docs.isError}>
      {rows.length === 0 ? (
        <p className="text-sm text-muted-foreground">{copy.documentsEmpty}</p>
      ) : (
        <Table>
          <TableHeader>
            <TableRow>
              <TableHead>Filename</TableHead>
              <TableHead>Status</TableHead>
              <TableHead>Size</TableHead>
              <TableHead>Created</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {rows.map((doc) => (
              <TableRow key={doc.id}>
                <TableCell>
                  <Link to={`/documents/${doc.id}`} className="font-medium text-primary hover:underline">
                    {doc.filename}
                  </Link>
                </TableCell>
                <TableCell>
                  <StatusBadge status={doc.status} />
                </TableCell>
                <TableCell>{formatBytes(doc.size_bytes)}</TableCell>
                <TableCell className="text-muted-foreground">{formatDate(doc.created_at)}</TableCell>
              </TableRow>
            ))}
          </TableBody>
        </Table>
      )}
    </QueryState>
  );
}
