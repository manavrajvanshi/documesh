export const eggsEnabled = import.meta.env.VITE_EASTER_EGGS === "true";

const defaultCopy = {
  uploadSuccess: "Document uploaded.",
  processing: "Processing...",
  emptySearch: "No results found.",
  premiumRequired: "Upgrade required.",
  premiumAlreadyTitle: "You're already Premium",
  premiumAlreadyMessage:
    "Dedicated data plane, semantic search, the works. There's nothing left to upgrade except your folder names.",
  premiumAlreadyButton: "Peak billing achieved",
  loginFailure: "Invalid credentials.",
  searchPlaceholder: "Search documents...",
  searchKeywordResultsTitle: "Keyword matches",
  searchSemanticResultsTitle: "Semantic matches",
  searchSemanticPremium: "Semantic search requires Premium.",
  searchSimilarityLabel: "Semantic match strictness",
  searchSimilarityHint: "Filters semantic matches by minimum similarity score.",
  searchSimilarityLoose: "Trust the vibes",
  searchSimilarityStrict: "Serious business only",
  documentsEmpty: "No documents yet. Upload your first file to get started.",
  ollamaDescription: "Ollama"
};

const eggCopy = {
  uploadSuccess: "Document ingested. We promise not to read it aloud at parties.",
  processing: "Teaching your PDF some manners...",
  emptySearch: "Even our semantic engine is drawing a blank. Try different words?",
  premiumRequired: "Your free tier filed for bankruptcy. Premium still accepts PDFs.",
  premiumAlreadyTitle: "Premium? Per usual.",
  premiumAlreadyMessage:
    "Semantic search unlocked. Enigma already cracked. We can't upgrade you further without inventing Ultra Premium.",
  premiumAlreadyButton: "Downgrade to free (nice try)",
  loginFailure: "Nice try. Our bouncer doesn't know you.",
  searchPlaceholder: "Ctrl+F but make it semantic...",
  searchKeywordResultsTitle: "Keyword matches",
  searchSemanticResultsTitle: "Semantic matches",
  searchSemanticPremium: "Semantic search is a Premium perk.",
  searchSimilarityLabel: "Semantic match strictness",
  searchSimilarityHint: "Filters semantic matches by minimum similarity score.",
  searchSimilarityLoose: "Trust the vibes",
  searchSimilarityStrict: "Serious business only",
  documentsEmpty: "No documents yet. Your folder `misc_final_FINAL_v2(1).pdf` is looking lonely.",
  ollamaDescription: "Ollama - runs locally. Judgment included."
};

export const copy = eggsEnabled ? eggCopy : defaultCopy;
