package flow

import (
	"slices"

	"github.com/voocel/ainovel-cli/internal/domain"
	storepkg "github.com/voocel/ainovel-cli/internal/store"
)

// ContestPolicy 是 Host 配置注入到 Router 的写作竞赛策略。
type ContestPolicy struct {
	Enabled bool
	Writers []ContestWriter
}

// LoadState 从 Store 读取 Route 所需的全部事实。
// 这是路由的"IO 边界"：所有读取集中在这里，Route 保持纯。
// 读取失败按保守默认填充（has*=false, boundary=nil），让 Router 倾向重派而非跳过。
func LoadState(store *storepkg.Store, contest ContestPolicy) State {
	s := State{
		FoundationMissing: store.FoundationMissing(),
	}
	progress, err := store.Progress.Load()
	if err != nil || progress == nil {
		return s
	}
	s.Progress = progress

	if n := len(progress.CompletedChapters); n > 0 {
		s.LastCompleted = progress.CompletedChapters[n-1]
		s.HasLastChapterReview = store.World.HasChapterReview(s.LastCompleted)
	}

	// 弧边界仅在分层模式且有已完成章节时才计算
	if progress.Layered && s.LastCompleted > 0 {
		if boundary, berr := store.Outline.CheckArcBoundary(s.LastCompleted); berr == nil && boundary != nil {
			s.ArcBoundary = boundary
			if boundary.IsArcEnd {
				s.HasArcReview = store.World.HasArcReview(s.LastCompleted)
				s.HasArcSummary = store.Summaries.HasArcSummary(boundary.Volume, boundary.Arc)
				if boundary.IsVolumeEnd {
					s.HasVolumeSummary = store.Summaries.HasVolumeSummary(boundary.Volume)
				}
			}
		}
	}
	s.Contest = loadContestState(store, progress, contest)

	return s
}

func loadContestState(store *storepkg.Store, progress *domain.Progress, policy ContestPolicy) ContestState {
	if !policy.Enabled || progress == nil || progress.Phase != domain.PhaseWriting {
		return ContestState{}
	}
	if progress.Flow == domain.FlowReviewing ||
		progress.Flow == domain.FlowRewriting ||
		progress.Flow == domain.FlowPolishing ||
		progress.Flow == domain.FlowSteering {
		return ContestState{}
	}
	next := progress.NextChapter()
	if next <= 0 {
		return ContestState{}
	}

	candidates, _ := store.Drafts.LoadCandidateDrafts(next)
	selection, _ := store.Drafts.LoadCandidateSelection(next)
	formalDraft, _ := store.Drafts.LoadDraft(next)
	doneIDs := make([]string, 0, len(candidates))
	for _, candidate := range candidates {
		doneIDs = append(doneIDs, candidate.WriterID)
	}

	writers := make([]ContestWriter, 0, len(policy.Writers))
	for _, writer := range policy.Writers {
		writer.Done = slices.Contains(doneIDs, writer.WriterID)
		writers = append(writers, writer)
	}

	state := ContestState{
		Enabled:            len(writers) > 0,
		Chapter:            next,
		Writers:            writers,
		RequiredCandidates: len(writers),
		CandidateCount:     len(candidates),
		Selected:           selection != nil,
		FormalDraftReady:   formalDraft != "",
	}
	if selection != nil {
		state.RevisionBrief = selection.RevisionBrief
	}
	return state
}
