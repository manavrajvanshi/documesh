import { FormEvent, useEffect, useMemo, useRef, useState } from "react";
import { Link } from "react-router-dom";
import { useQuery } from "@tanstack/react-query";
import { Search } from "lucide-react";
import { HelpHint } from "@/components/HelpHint";
import { api } from "@/api/client";
import type { Plan, SearchResponse, SearchResult } from "@/api/types";
import { FetchingLoader } from "@/components/FetchingLoader";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { copy } from "@/copy/messages";
import { splitByQueryTerms } from "@/lib/highlight";
import { dedupeSemanticFromKeyword, filterSemanticResults } from "@/lib/searchResults";
import {
  DEFAULT_SIMILARITY,
  SIMILARITY_MAX,
  SIMILARITY_MIN,
  SIMILARITY_STEP,
  similarityLabel
} from "@/lib/similarity";
import { cn } from "@/lib/utils";

function SnippetBox({ value, query }: { value: string; query: string }) {
  const parts = splitByQueryTerms(value, query);

  return (
    <div
      className={cn(
        "w-full min-w-0 rounded-lg border border-input bg-muted/40 px-2.5 py-2",
        "text-sm text-muted-foreground whitespace-pre-wrap break-words"
      )}
    >
      {parts.map((part, index) =>
        part.match ? (
          <mark key={index} className="rounded-sm bg-amber-200/80 px-0.5 text-foreground dark:bg-amber-500/30">
            {part.text}
          </mark>
        ) : (
          <span key={index}>{part.text}</span>
        )
      )}
    </div>
  );
}

function ResultsTable({
  title,
  results,
  query,
  emptyMessage,
  showMatchScore = false
}: {
  title: string;
  results: SearchResult[];
  query: string;
  emptyMessage: string;
  showMatchScore?: boolean;
}) {
  return (
    <section className="space-y-2">
      <h3 className="text-sm font-medium text-foreground">
        {title}
        <span className="ml-2 font-normal text-muted-foreground">
          ({results.length} result{results.length !== 1 ? "s" : ""})
        </span>
      </h3>
      {results.length === 0 ? (
        <p className="text-sm text-muted-foreground">{emptyMessage}</p>
      ) : (
        <Table className="table-fixed">
          <TableHeader>
            <TableRow>
              <TableHead className={showMatchScore ? "w-[22%]" : "w-[30%]"}>Filename</TableHead>
              {showMatchScore && <TableHead className="w-[14%]">Match</TableHead>}
              <TableHead>Snippet</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {results.map((row) => (
              <TableRow key={row.document_id} className="align-top">
                <TableCell className="py-3">
                  <Link to={`/documents/${row.document_id}`} className="font-medium text-primary hover:underline">
                    {row.filename}
                  </Link>
                </TableCell>
                {showMatchScore && (
                  <TableCell className="py-3 text-sm text-muted-foreground">
                    <span className="font-medium text-foreground">{Math.round(row.rank * 100)}%</span>
                    <span className="mt-0.5 block text-xs">{similarityLabel(row.rank)}</span>
                  </TableCell>
                )}
                <TableCell className="py-3">
                  <SnippetBox value={row.snippet} query={query} />
                </TableCell>
              </TableRow>
            ))}
          </TableBody>
        </Table>
      )}
    </section>
  );
}

export function SearchPanel() {
  const [q, setQ] = useState("");
  const [minRank, setMinRank] = useState(DEFAULT_SIMILARITY);
  const [results, setResults] = useState<SearchResponse | null>(null);
  const [searching, setSearching] = useState(false);
  const [searchError, setSearchError] = useState<string | null>(null);
  const lastQueryRef = useRef("");

  const plan = useQuery({
    queryKey: ["plan"],
    queryFn: () => api<Plan>("/users/me/plan")
  });

  const semanticAvailable = plan.data?.plan === "premium";

  async function runSearch(query: string, rank: number) {
    if (!query.trim()) {
      return;
    }
    setSearching(true);
    setSearchError(null);
    try {
      const params = new URLSearchParams({ q: query, min_rank: String(rank) });
      const response = await api<SearchResponse>(`/search?${params.toString()}`);
      setResults({
        ...response,
        keyword_results: response.keyword_results ?? [],
        semantic_results: response.semantic_results ?? []
      });
      lastQueryRef.current = query;
    } catch (err) {
      setResults(null);
      setSearchError(err instanceof Error ? err.message : "Search failed");
    } finally {
      setSearching(false);
    }
  }

  async function search(event: FormEvent) {
    event.preventDefault();
    await runSearch(q, minRank);
  }

  useEffect(() => {
    if (!results || !lastQueryRef.current) {
      return;
    }
    const handle = window.setTimeout(() => {
      void runSearch(lastQueryRef.current, minRank);
    }, 300);
    return () => window.clearTimeout(handle);
  }, [minRank]);

  const keywordResults = results?.keyword_results ?? [];
  const semanticResults = useMemo(() => {
    const filtered = filterSemanticResults(results?.semantic_results ?? [], minRank);
    return dedupeSemanticFromKeyword(filtered, keywordResults);
  }, [results?.semantic_results, keywordResults, minRank]);
  const totalResults = keywordResults.length + semanticResults.length;

  return (
    <div className="space-y-4">
      <form onSubmit={search} className="space-y-3">
        <div className="flex flex-col gap-3 sm:flex-row sm:items-center">
          <div className="flex min-w-0 flex-1 flex-col gap-1.5">
            <label htmlFor="search-query" className="sr-only">
              Search query
            </label>
            <Input
              id="search-query"
              value={q}
              onChange={(e) => setQ(e.target.value)}
              placeholder={copy.searchPlaceholder}
              className="w-full"
            />
          </div>
          <Button type="submit" disabled={searching || !q.trim()} className="gap-2 sm:w-auto">
            <Search className="size-4" />
            Search
          </Button>
        </div>

        {semanticAvailable && (
          <div className="max-w-sm space-y-1">
            <div className="flex items-center justify-between gap-2 text-xs text-muted-foreground">
              <span>{similarityLabel(minRank)}</span>
              <span>{Math.round(minRank * 100)}% minimum</span>
            </div>
            <div className="flex justify-end">
              <HelpHint content={copy.searchSimilarityHint} />
            </div>
            <input
              id="similarity-threshold"
              type="range"
              min={SIMILARITY_MIN}
              max={SIMILARITY_MAX}
              step={SIMILARITY_STEP}
              value={minRank}
              onChange={(e) => setMinRank(Number(e.target.value))}
              className="h-1 w-full cursor-pointer accent-primary"
              aria-valuemin={SIMILARITY_MIN}
              aria-valuemax={SIMILARITY_MAX}
              aria-valuenow={minRank}
              aria-label={copy.searchSimilarityLabel}
            />
            <div className="flex justify-between gap-2 text-[9px] leading-tight text-muted-foreground">
              <span>{copy.searchSimilarityLoose}</span>
              <span className="text-right">{copy.searchSimilarityStrict}</span>
            </div>
          </div>
        )}
      </form>

      {searching && <FetchingLoader label="Sniffing the corpus for matches…" />}

      {!searching && searchError && (
        <p className="text-sm text-destructive">{searchError}</p>
      )}

      {!searching && !searchError && !results && (
        <p className="text-sm text-muted-foreground">{copy.emptySearch}</p>
      )}

      {!searching && results && totalResults === 0 && (
        <p className="text-sm text-muted-foreground">
          No results for &ldquo;{results.query}&rdquo;.
          {semanticAvailable
            ? ` Try moving the slider toward "${copy.searchSimilarityLoose}".`
            : " Try different keywords or upgrade for semantic search."}
        </p>
      )}

      {!searching && results && totalResults > 0 && (
        <div className="space-y-6">
          <p className="text-sm text-muted-foreground">
            {totalResults} result{totalResults !== 1 ? "s" : ""} for &ldquo;{results.query}&rdquo;
          </p>
          <ResultsTable
            title={copy.searchKeywordResultsTitle}
            results={keywordResults}
            query={results.query}
            emptyMessage={`No keyword matches for "${results.query}".`}
          />
          {semanticAvailable ? (
            <ResultsTable
              title={copy.searchSemanticResultsTitle}
              results={semanticResults}
              query={results.query}
              emptyMessage={`No semantic matches for "${results.query}". Try moving the slider toward "${copy.searchSimilarityLoose}".`}
              showMatchScore
            />
          ) : (
            <section className="space-y-2">
              <h3 className="text-sm font-medium text-foreground">{copy.searchSemanticResultsTitle}</h3>
              <p className="text-sm text-muted-foreground">{copy.searchSemanticPremium}</p>
            </section>
          )}
        </div>
      )}
    </div>
  );
}
