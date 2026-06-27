function escapeRegex(value: string): string {
  return value.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");
}

export type HighlightPart = {
  text: string;
  match: boolean;
};

export function splitByQueryTerms(snippet: string, query: string): HighlightPart[] {
  const trimmed = query.trim();
  if (!trimmed) {
    return [{ text: snippet, match: false }];
  }

  const terms = Array.from(
    new Set(
      trimmed
        .toLowerCase()
        .split(/\s+/)
        .filter((term) => term.length >= 2)
    )
  );
  if (terms.length === 0) {
    return [{ text: snippet, match: false }];
  }

  const pattern = new RegExp(`(?<![\\w])(${terms.map(escapeRegex).join("|")})(?![\\w])`, "gi");
  const parts: HighlightPart[] = [];
  let lastIndex = 0;

  for (const match of snippet.matchAll(pattern)) {
    const index = match.index ?? 0;
    if (index > lastIndex) {
      parts.push({ text: snippet.slice(lastIndex, index), match: false });
    }
    parts.push({ text: match[0], match: true });
    lastIndex = index + match[0].length;
  }

  if (lastIndex < snippet.length) {
    parts.push({ text: snippet.slice(lastIndex), match: false });
  }
  if (parts.length === 0) {
    return [{ text: snippet, match: false }];
  }
  return parts;
}
