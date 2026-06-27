export const SIMILARITY_MIN = 0;
export const SIMILARITY_MAX = 1;
export const DEFAULT_SIMILARITY = 0.3;
export const SIMILARITY_STEP = 0.01;

type SimilarityZone = {
  label: string;
  description: string;
  max: number;
};

const SIMILARITY_ZONES: SimilarityZone[] = [
  {
    label: "Any match",
    description: "No minimum threshold — include all semantic hits",
    max: 0.25
  },
  {
    label: "Loosely similar",
    description: "Cast a wide net — includes tangentially related documents",
    max: 0.5
  },
  {
    label: "Close match",
    description: "Results should clearly relate to your query",
    max: 0.75
  },
  {
    label: "Strict match",
    description: "Only strong semantic matches",
    max: SIMILARITY_MAX
  }
];

export function similarityZone(minRank: number): SimilarityZone {
  const clamped = Math.max(SIMILARITY_MIN, Math.min(SIMILARITY_MAX, minRank));
  return (
    SIMILARITY_ZONES.find((zone) => clamped <= zone.max) ??
    SIMILARITY_ZONES[SIMILARITY_ZONES.length - 1]
  );
}

export function similarityLabel(minRank: number): string {
  return similarityZone(minRank).label;
}

export function similarityDescription(minRank: number): string {
  return similarityZone(minRank).description;
}
