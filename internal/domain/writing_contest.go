package domain

// WritingContestConfig controls the optional parallel writer contest flow.
// When enabled, Host asks multiple candidate writers to draft the same chapter,
// then routes a reviewer to choose one draft before the regular writer commits.
type WritingContestConfig struct {
	Enabled         bool            `json:"enabled,omitempty"`
	Writers         []WriterPersona `json:"writers,omitempty"`
	ReviewerPersona string          `json:"reviewer_persona,omitempty"`
}

// WriterPersona describes one candidate writer lane.
type WriterPersona struct {
	ID      string `json:"id"`
	Name    string `json:"name,omitempty"`
	Persona string `json:"persona"`
}

// CandidateDraft is a single isolated candidate draft for one chapter.
type CandidateDraft struct {
	Chapter    int    `json:"chapter"`
	WriterID   string `json:"writer_id"`
	WriterName string `json:"writer_name,omitempty"`
	Persona    string `json:"persona,omitempty"`
	Content    string `json:"content,omitempty"`
	WordCount  int    `json:"word_count"`
	SavedAt    string `json:"saved_at,omitempty"`
}

// CandidateSelection records the reviewer's winner and revision guidance.
type CandidateSelection struct {
	Chapter       int              `json:"chapter"`
	WinnerID      string           `json:"winner_id"`
	Scores        []CandidateScore `json:"scores"`
	Rationale     string           `json:"rationale"`
	RevisionBrief string           `json:"revision_brief,omitempty"`
	SelectedAt    string           `json:"selected_at,omitempty"`
}

// CandidateScore is the reviewer's per-candidate score.
type CandidateScore struct {
	WriterID string `json:"writer_id"`
	Score    int    `json:"score"`
	Comment  string `json:"comment"`
}
