package collab

import "time"

// ACLScope captures the exact BU and Group filter enforced before LLM prompting.
type ACLScope struct {
	UserID           string
	PermittedBUIDs   []string
	PermittedGroups  []string
	RequestedBUIDs   []string
}

// KnowledgeChunk is a single ACL-filtered company knowledge item eligible for prompt injection.
type KnowledgeChunk struct {
	NodeID          string
	BUID            string
	VisibilityGroup string
	NodeType        string
	LifecycleState  string
	Title           string
	Summary         string
	Rules           []string
	CornerCases     []string
}

// Citation identifies a permitted knowledge node referenced in an AI answer.
type Citation struct {
	NodeID   string
	BUID     string
	NodeType string
	Title    string
}

// Answer is the grounded response returned by the Shared Collaborative AI Gateway.
type Answer struct {
	Answer           string
	Provider         string
	Model            string
	PromptTokens     int
	CompletionTokens int
	LatencyMs        int64
	ACLScopeApplied  ACLScope
	Citations        []Citation
	AnsweredAt       time.Time
}
