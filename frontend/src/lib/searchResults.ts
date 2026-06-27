import type { SearchResult } from "@/api/types";

export function filterSemanticResults(semantic: SearchResult[], minRank: number): SearchResult[] {
  if (minRank <= 0) {
    return semantic;
  }
  return semantic.filter((row) => row.rank >= minRank);
}

export function dedupeSemanticFromKeyword(
  semantic: SearchResult[],
  keywordResults: SearchResult[]
): SearchResult[] {
  const keywordIds = new Set(keywordResults.map((row) => row.document_id));
  return semantic.filter((row) => !keywordIds.has(row.document_id));
}
