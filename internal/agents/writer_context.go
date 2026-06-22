package agents

import (
	"time"

	"github.com/voocel/agentcore"
	corecontext "github.com/voocel/agentcore/context"
	"github.com/voocel/ainovel-cli/internal/agents/ctxpack"
	"github.com/voocel/ainovel-cli/internal/bootstrap"
	"github.com/voocel/ainovel-cli/internal/store"
)

func newWriterContextManagerFactory(
	cfg bootstrap.Config,
	store *store.Store,
	restore *ctxpack.WriterRestorePack,
) func(agentcore.ChatModel) agentcore.ContextManager {
	return func(model agentcore.ChatModel) agentcore.ContextManager {
		// 每次 subagent(writer) 调用都会重建，从当前 runModel 读取最新模型名。
		// /model 切换 writer 后下一章自动用新窗口。
		window, _ := cfg.ResolveContextWindow(bootstrap.ModelName(model))
		return newContextManager(contextManagerConfig{
			Model:            model,
			ContextWindow:    window,
			ReserveTokens:    bootstrap.CompactReserveTokens(window),
			KeepRecentTokens: 20000,
			Agent:            "writer",
			ToolMicrocompact: &corecontext.ToolResultMicrocompactConfig{
				IdleThreshold: 5 * time.Minute,
			},
			ExtraStrategies: []corecontext.Strategy{
				ctxpack.NewStoreSummaryCompact(ctxpack.StoreSummaryCompactConfig{
					Store:            store,
					KeepRecentTokens: 20000,
				}),
			},
			Summary: &corecontext.FullSummaryConfig{
				PostSummaryHooks:    []corecontext.PostSummaryHook{restore.Hook()},
				SystemPrompt:        ctxpack.WriterSummarySystemPrompt,
				SummaryPrompt:       ctxpack.WriterSummaryPrompt,
				UpdateSummaryPrompt: ctxpack.WriterUpdateSummaryPrompt,
				TurnPrefixPrompt:    ctxpack.WriterTurnPrefixPrompt,
			},
		})
	}
}
