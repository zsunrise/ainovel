package host

import "sync"

// BudgetWarnRatio 预算告警阈值：累计成本达预算 80% 时发一次提醒。
// 导出给 TUI 做同一阈值的颜色分级，避免展示层另写一份数字。
const BudgetWarnRatio = 0.8

// budgetGuard 是成本预算闸门。
//
// 语义（与 bootstrap.Config.BudgetUSD 注释一致）：
//   - 预算口径是"本书累计成本"（UsageTracker 跨会话累计，含启动时 replay 回填），
//     不是单次会话增量——写长篇通常跨多次启动，按会话算会让预算形同虚设。
//   - 达 80% 触发一次 onWarn；达 100% 触发一次 onPause。
//   - 两个动作整个进程生命周期各只触发一次：暂停后用户手动 Continue 视为
//     "知情接受超支"，不再反复打断（否则每条消息都会再次 Abort，创作无法继续）。
//   - limit <= 0 时整个 guard 永久 no-op。
//
// 并发：Check 由 OnMessage 回调线程调用（可能多 agent 并发），用 mu 保证
// warned/paused 的判定与置位原子；动作回调在锁外执行，避免回调内再进 Host 锁死锁。
type budgetGuard struct {
	limit  float64
	totals func() float64 // 返回当前累计成本（美元）

	mu     sync.Mutex
	warned bool
	paused bool

	onWarn  func(cost, limit float64)
	onPause func(cost, limit float64)
}

// newBudgetGuard 创建预算闸门。totals 必须非 nil（limit <= 0 时不会被调用）。
func newBudgetGuard(limit float64, totals func() float64) *budgetGuard {
	return &budgetGuard{limit: limit, totals: totals}
}

// bind 注入动作回调。Host 构造完成后调用一次；bind 之前 Check 只会推进
// 状态判定所需的读取，不会触发动作（实际不可能发生：Record 只在 Prompt 之后才有）。
func (g *budgetGuard) bind(onWarn, onPause func(cost, limit float64)) {
	if g == nil {
		return
	}
	g.mu.Lock()
	g.onWarn = onWarn
	g.onPause = onPause
	g.mu.Unlock()
}

// Check 读取最新累计成本并按状态机触发动作。每次 usage Record 后调用。
func (g *budgetGuard) Check() {
	if g == nil || g.limit <= 0 {
		return
	}
	cost := g.totals()

	g.mu.Lock()
	var fire func(cost, limit float64)
	switch {
	case !g.paused && cost >= g.limit:
		// 直接越过 100%：warned 一并置位，避免补发一条迟到的 80% 告警。
		g.paused = true
		g.warned = true
		fire = g.onPause
	case !g.warned && cost >= g.limit*BudgetWarnRatio:
		g.warned = true
		fire = g.onWarn
	}
	g.mu.Unlock()

	if fire != nil {
		fire(cost, g.limit)
	}
}
