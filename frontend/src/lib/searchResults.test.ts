import { describe, expect, it } from "vitest";
import { dedupeSemanticFromKeyword, filterSemanticResults } from "./searchResults";

const semantic = [
  { document_id: "a", filename: "a.txt", snippet: "alpha", rank: 0.9 },
  { document_id: "b", filename: "b.txt", snippet: "beta", rank: 0.4 },
  { document_id: "c", filename: "c.txt", snippet: "gamma", rank: 0.2 }
];

const keyword = [{ document_id: "b", filename: "b.txt", snippet: "beta hit", rank: 0.5 }];

describe("filterSemanticResults", () => {
  it("keeps rows above the threshold", () => {
    expect(filterSemanticResults(semantic, 0.5).map((row) => row.document_id)).toEqual(["a"]);
  });

  it("returns all rows when threshold is zero", () => {
    expect(filterSemanticResults(semantic, 0)).toHaveLength(3);
  });
});

describe("dedupeSemanticFromKeyword", () => {
  it("removes semantic rows that already appear in keyword results", () => {
    expect(dedupeSemanticFromKeyword(semantic, keyword).map((row) => row.document_id)).toEqual(["a", "c"]);
  });
});
