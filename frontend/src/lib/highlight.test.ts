import { describe, expect, it } from "vitest";
import { splitByQueryTerms } from "@/lib/highlight";

describe("splitByQueryTerms", () => {
  it("highlights whole words only", () => {
    const parts = splitByQueryTerms("current parent rental", "rent");
    const matches = parts.filter((part) => part.match).map((part) => part.text.toLowerCase());
    expect(matches).toEqual(["rental"]);
  });

  it("highlights multiple query terms on word boundaries", () => {
    const parts = splitByQueryTerms("monthly rent payment", "monthly rent");
    const matches = parts.filter((part) => part.match).map((part) => part.text.toLowerCase());
    expect(matches).toEqual(["monthly", "rent"]);
  });
});
