export type PlanTier = "free" | "premium";

export type Plan = {
  plan: PlanTier;
  uploads_this_month: number;
  max_uploads_per_month: number;
  searches_this_month: number;
  max_searches_per_month: number;
};

export type TenantTier = "shared" | "dedicated";
export type TenantStatus = "active" | "provisioning" | "migrating" | "failed";

export type Tenant = {
  tenant_id: string;
  tier: TenantTier;
  status: TenantStatus;
  bucket: string;
};

export type LLMSettings = {
  provider: string;
  model_default?: string;
  key_preview?: string;
};

export type DocumentStatus = "pending" | "processing" | "ready" | "failed";

export type Document = {
  id: string;
  user_id: string;
  filename: string;
  mime_type: string;
  size_bytes: number;
  storage_key: string;
  status: DocumentStatus;
  extracted_json?: Record<string, unknown>;
  created_at: string;
};

export type PaginatedDocuments = {
  data: Document[];
  limit: number;
  offset: number;
};

export type RedactionRegion = {
  page: number;
  x: number;
  y: number;
  width: number;
  height: number;
};

export type RedactionSession = {
  document_id: string;
  regions: RedactionRegion[];
};

export type SearchResult = {
  document_id: string;
  filename: string;
  snippet: string;
  rank: number;
};

export type SearchResponse = {
  keyword_results: SearchResult[];
  semantic_results: SearchResult[];
  query: string;
  min_rank?: number;
};

export type DocumentSummary = {
  id: string;
  filename: string;
  size_bytes: number;
};

export type SearchSummary = {
  query: string;
  count: number;
};

export type StatsResponse = {
  documents: {
    upload_count: number;
    largest_docs: DocumentSummary[];
    most_searched: SearchSummary[];
  };
  usage: {
    period: string;
    uploads_count: number;
    search_count: number;
    llm_tokens: number;
  };
};
