// Package copy provides user-facing message strings.
// When EASTER_EGGS_ENABLED is true, variant messages replace the default copy.
// Easter egg copy is additive — real error codes/messages still work when disabled.
package copy

// Messages holds user-facing copy strings for both standard and easter-egg variants.
type Messages struct {
	UploadSuccess string
	Processing    string
	EmptySearch   string
	Premium402    string
	NotFound404   string
	RateLimit429  string
	LoginFailure  string
	DeleteConfirm string
}

// Standard is the production-safe copy used when easter eggs are disabled.
var Standard = Messages{
	UploadSuccess: "Document uploaded.",
	Processing:    "Processing…",
	EmptySearch:   "No results found.",
	Premium402:    "Upgrade required.",
	NotFound404:   "Document not found.",
	RateLimit429:  "Too many requests.",
	LoginFailure:  "Invalid credentials.",
	DeleteConfirm: "Delete this document?",
}

// EasterEgg is used when EASTER_EGGS_ENABLED is true.
var EasterEgg = Messages{
	UploadSuccess: "Document ingested. We promise not to read it aloud at parties.",
	Processing:    "Teaching your PDF some manners…",
	EmptySearch:   "Even our semantic engine is drawing a blank. Try different words?",
	Premium402:    "Your free tier filed for bankruptcy. Premium still accepts PDFs.",
	NotFound404:   "This document has ghosted us.",
	RateLimit429:  "Slow down, speed reader. The indexes need a breather.",
	LoginFailure:  "Nice try. Our bouncer doesn't know you.",
	DeleteConfirm: "Send it to the shredder in the sky?",
}

// For returns the appropriate Messages based on the easter-eggs flag.
func For(easterEggsEnabled bool) Messages {
	if easterEggsEnabled {
		return EasterEgg
	}
	return Standard
}
