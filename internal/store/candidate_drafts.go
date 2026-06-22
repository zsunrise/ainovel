package store

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"time"

	"github.com/voocel/ainovel-cli/internal/domain"
)

var candidateIDRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,63}$`)

type candidateDraftMeta struct {
	Chapter    int    `json:"chapter"`
	WriterID   string `json:"writer_id"`
	WriterName string `json:"writer_name,omitempty"`
	Persona    string `json:"persona,omitempty"`
	WordCount  int    `json:"word_count"`
	SavedAt    string `json:"saved_at,omitempty"`
}

func candidateDir(chapter int) string {
	return fmt.Sprintf("drafts/%02d.candidates", chapter)
}

func candidateMarkdownPath(chapter int, writerID string) string {
	return filepath.ToSlash(filepath.Join(candidateDir(chapter), writerID+".md"))
}

func candidateMetaPath(chapter int, writerID string) string {
	return filepath.ToSlash(filepath.Join(candidateDir(chapter), writerID+".json"))
}

func candidateSelectionPath(chapter int) string {
	return filepath.ToSlash(filepath.Join(candidateDir(chapter), "selection.json"))
}

// SaveCandidateDraft stores a candidate draft in an isolated per-writer slot.
func (s *DraftStore) SaveCandidateDraft(d domain.CandidateDraft) error {
	if d.Chapter <= 0 {
		return fmt.Errorf("chapter must be > 0")
	}
	if !candidateIDRe.MatchString(d.WriterID) {
		return fmt.Errorf("invalid writer_id %q", d.WriterID)
	}
	if d.Content == "" {
		return fmt.Errorf("content must not be empty")
	}
	d.WordCount = domain.WordCount(d.Content)
	if d.SavedAt == "" {
		d.SavedAt = time.Now().Format(time.RFC3339)
	}
	meta := candidateDraftMeta{
		Chapter:    d.Chapter,
		WriterID:   d.WriterID,
		WriterName: d.WriterName,
		Persona:    d.Persona,
		WordCount:  d.WordCount,
		SavedAt:    d.SavedAt,
	}
	return s.io.WithWriteLock(func() error {
		if err := s.io.WriteFileUnlocked(candidateMarkdownPath(d.Chapter, d.WriterID), []byte(d.Content)); err != nil {
			return err
		}
		return s.io.WriteJSONUnlocked(candidateMetaPath(d.Chapter, d.WriterID), meta)
	})
}

// LoadCandidateDrafts loads all candidate drafts for a chapter ordered by writer_id.
func (s *DraftStore) LoadCandidateDrafts(chapter int) ([]domain.CandidateDraft, error) {
	if chapter <= 0 {
		return nil, fmt.Errorf("chapter must be > 0")
	}
	s.io.mu.RLock()
	defer s.io.mu.RUnlock()

	dir := candidateDir(chapter)
	entries, err := os.ReadDir(s.io.path(dir))
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []domain.CandidateDraft
	for _, entry := range entries {
		if entry.IsDir() || filepath.Ext(entry.Name()) != ".json" || entry.Name() == "selection.json" {
			continue
		}
		var meta candidateDraftMeta
		if err := s.io.ReadJSONUnlocked(filepath.ToSlash(filepath.Join(dir, entry.Name())), &meta); err != nil {
			return nil, err
		}
		content, err := s.io.ReadFileUnlocked(candidateMarkdownPath(chapter, meta.WriterID))
		if err != nil {
			return nil, err
		}
		out = append(out, domain.CandidateDraft{
			Chapter:    meta.Chapter,
			WriterID:   meta.WriterID,
			WriterName: meta.WriterName,
			Persona:    meta.Persona,
			Content:    string(content),
			WordCount:  meta.WordCount,
			SavedAt:    meta.SavedAt,
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].WriterID < out[j].WriterID })
	return out, nil
}

// LoadCandidateDraft loads one candidate draft by writer_id.
func (s *DraftStore) LoadCandidateDraft(chapter int, writerID string) (*domain.CandidateDraft, error) {
	candidates, err := s.LoadCandidateDrafts(chapter)
	if err != nil {
		return nil, err
	}
	for _, candidate := range candidates {
		if candidate.WriterID == writerID {
			c := candidate
			return &c, nil
		}
	}
	return nil, nil
}

// SaveCandidateSelection persists the reviewer's winning choice.
func (s *DraftStore) SaveCandidateSelection(sel domain.CandidateSelection) error {
	if sel.Chapter <= 0 {
		return fmt.Errorf("chapter must be > 0")
	}
	if !candidateIDRe.MatchString(sel.WinnerID) {
		return fmt.Errorf("invalid winner_id %q", sel.WinnerID)
	}
	if sel.Rationale == "" {
		return fmt.Errorf("rationale must not be empty")
	}
	if sel.SelectedAt == "" {
		sel.SelectedAt = time.Now().Format(time.RFC3339)
	}
	return s.io.WriteJSON(candidateSelectionPath(sel.Chapter), sel)
}

// LoadCandidateSelection reads the persisted selection for a chapter.
func (s *DraftStore) LoadCandidateSelection(chapter int) (*domain.CandidateSelection, error) {
	var sel domain.CandidateSelection
	if err := s.io.ReadJSON(candidateSelectionPath(chapter), &sel); err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	return &sel, nil
}

// CandidateDraftCount returns the number of isolated candidate drafts.
func (s *DraftStore) CandidateDraftCount(chapter int) int {
	candidates, err := s.LoadCandidateDrafts(chapter)
	if err != nil {
		return 0
	}
	return len(candidates)
}

// CandidateSelectionExists reports whether a chapter already has a winner.
func (s *DraftStore) CandidateSelectionExists(chapter int) bool {
	selection, err := s.LoadCandidateSelection(chapter)
	return err == nil && selection != nil
}
