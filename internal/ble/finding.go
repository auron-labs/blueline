package ble

// finding.go: what a design check reports. The checks in this package and
// the session's, which know the fonts, icons, links and scripts, and the tool
// host's component candidates all report Findings of the kinds listed here.

// Finding is one issue a design check reports about a layer.
type Finding struct {
	NodeID   string `json:"nodeId"`
	Property string `json:"property"` // "padding[1]" addresses one entry of a padding list
	Kind     string `json:"kind"`
	// Value is the literal, the unresolved "$token" reference, the edges an
	// overflow passes ("bottom by 20"), or empty for a detached instance.
	Value any `json:"value,omitempty"`
	// SuggestedTokens are qualified "$alias:name" references, best match first.
	SuggestedTokens []string `json:"suggestedTokens,omitempty"`
	Component       string   `json:"component,omitempty"`
	// Problem says why an icon cannot be drawn, why a token has no value, or
	// which top-level frame an overlap is with and where.
	Problem string `json:"problem,omitempty"`
	// Candidate is the repeated-subtree data of a component-candidate finding.
	Candidate *ComponentCandidate `json:"candidate,omitempty"`
	// Spilling addresses the layers that pass the edges of an overflow's frame.
	Spilling []string `json:"-"`
	// With is the other layer of an overlap.
	With string `json:"-"`
	// Advisory marks a finding that needs judgment in the rendered design.
	Advisory bool `json:"advisory,omitempty"`
}

// Kinds of the binding check (BindingCheck).
const (
	FindingLiteral          = "literal"
	FindingMissingToken     = "missing-token"
	FindingUnresolvedToken  = "unresolved-token"
	FindingDetachedInstance = "detached-instance"
)

// Kinds of the layout checks (RootOverflowFindings, OverlapFindings).
const (
	FindingOverlap  = "overlap"
	FindingOverflow = "overflow"
)

// Kinds of the quality check (LayerQuality).
const (
	FindingGeneratedID = "generated-id"
	FindingLowContrast = "low-contrast"
)

// Kinds of the taste check (LayerTaste). Taste findings are advisory, except
// placeholder copy.
const (
	FindingDefaultFont     = "default-font"
	FindingStockAccent     = "stock-accent"
	FindingWarmDefault     = "warm-default"
	FindingBorderAndShadow = "border-and-shadow"
	FindingNestedCards     = "nested-cards"
	FindingHeavyShadow     = "heavy-shadow"
	FindingSideStripe      = "side-stripe"
	FindingGradientText    = "gradient-text"
	FindingEmojiIcon       = "emoji-icon"
	FindingTrackedCaps     = "tracked-caps"
	FindingTypeSizes       = "type-sizes"
	FindingFlatType        = "flat-type"
	FindingTextAtEdge      = "text-at-edge"
	FindingPlaceholderCopy = "placeholder-copy"
	FindingCopyTell        = "copy-tell"
	FindingEmptyPicture    = "empty-picture"
)

// Kinds the session reports, which knows the installed fonts, loaded icons,
// presented frames and script runs, and the tool host's component candidates.
const (
	FindingFontFallback       = "font-fallback"
	FindingUnknownIcon        = "unknown-icon"
	FindingBrokenLink         = "broken-link"
	FindingScriptError        = "script-error"
	FindingComponentCandidate = "component-candidate"
)
