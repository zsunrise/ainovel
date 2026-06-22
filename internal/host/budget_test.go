package host

import (
	"sync"
	"testing"
)

// guardEvents 收集 guard 触发的动作序列，便于断言次序与次数。
type guardEvents struct {
	mu     sync.Mutex
	warns  []float64
	pauses []float64
}

func (e *guardEvents) bindTo(g *budgetGuard) {
	g.bind(
		func(cost, _ float64) {
			e.mu.Lock()
			e.warns = append(e.warns, cost)
			e.mu.Unlock()
		},
		func(cost, _ float64) {
			e.mu.Lock()
			e.pauses = append(e.pauses, cost)
			e.mu.Unlock()
		},
	)
}

func newTestGuard(limit float64, cost *float64) (*budgetGuard, *guardEvents) {
	g := newBudgetGuard(limit, func() float64 { return *cost })
	ev := &guardEvents{}
	ev.bindTo(g)
	return g, ev
}

func TestBudgetGuard_DisabledWhenNoLimit(t *testing.T) {
	cost := 999.0
	g, ev := newTestGuard(0, &cost)
	g.Check()
	if len(ev.warns) != 0 || len(ev.pauses) != 0 {
		t.Fatalf("limit=0 should be no-op, got warns=%v pauses=%v", ev.warns, ev.pauses)
	}
}

func TestBudgetGuard_WarnOnceAt80Percent(t *testing.T) {
	cost := 0.0
	g, ev := newTestGuard(10, &cost)

	cost = 7.9
	g.Check()
	if len(ev.warns) != 0 {
		t.Fatalf("below 80%% should not warn, got %v", ev.warns)
	}

	cost = 8.0
	g.Check()
	g.Check() // 第二次不重复告警
	if len(ev.warns) != 1 || ev.warns[0] != 8.0 {
		t.Fatalf("expected exactly one warn at 8.0, got %v", ev.warns)
	}
	if len(ev.pauses) != 0 {
		t.Fatalf("80%% should not pause, got %v", ev.pauses)
	}
}

func TestBudgetGuard_PauseOnceAtLimit(t *testing.T) {
	cost := 8.5
	g, ev := newTestGuard(10, &cost)
	g.Check() // warn

	cost = 10.0
	g.Check()
	cost = 12.0
	g.Check() // 超支继续创作（用户已接受）不再触发
	if len(ev.pauses) != 1 || ev.pauses[0] != 10.0 {
		t.Fatalf("expected exactly one pause at 10.0, got %v", ev.pauses)
	}
	if len(ev.warns) != 1 {
		t.Fatalf("expected one warn before pause, got %v", ev.warns)
	}
}

// 直接越过 100%（如启动时 replay 回填一笔大额累计）：只发 pause，不补发迟到的 warn。
func TestBudgetGuard_JumpStraightToPauseSkipsWarn(t *testing.T) {
	cost := 25.0
	g, ev := newTestGuard(10, &cost)
	g.Check()
	if len(ev.pauses) != 1 {
		t.Fatalf("expected one pause, got %v", ev.pauses)
	}
	if len(ev.warns) != 0 {
		t.Fatalf("warn should be suppressed when jumping straight past limit, got %v", ev.warns)
	}
	g.Check()
	if len(ev.pauses) != 1 || len(ev.warns) != 0 {
		t.Fatalf("subsequent checks must stay silent, got warns=%v pauses=%v", ev.warns, ev.pauses)
	}
}

func TestBudgetGuard_ConcurrentChecksFireActionsOnce(t *testing.T) {
	cost := 11.0
	g, ev := newTestGuard(10, &cost)

	var wg sync.WaitGroup
	for i := 0; i < 32; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			g.Check()
		}()
	}
	wg.Wait()
	if len(ev.pauses) != 1 {
		t.Fatalf("concurrent checks must pause exactly once, got %d", len(ev.pauses))
	}
}

func TestBudgetGuard_NilReceiverSafe(t *testing.T) {
	var g *budgetGuard
	g.Check() // 不应 panic
	g.bind(nil, nil)
}
