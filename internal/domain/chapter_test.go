package domain

import (
	"strings"
	"testing"
)

func TestShouldReviewIncludesGoldenFirstThreeChapters(t *testing.T) {
	for _, completed := range []int{1, 2, 3} {
		required, reason := ShouldReview(completed)
		if !required {
			t.Fatalf("ShouldReview(%d) required = false, want true", completed)
		}
		if !strings.Contains(reason, "黄金三章") {
			t.Fatalf("ShouldReview(%d) reason = %q, want 黄金三章", completed, reason)
		}
	}

	if required, reason := ShouldReview(4); required || reason != "" {
		t.Fatalf("ShouldReview(4) = (%v, %q), want no review", required, reason)
	}
	if required, reason := ShouldReview(5); !required || !strings.Contains(reason, "全局审阅") {
		t.Fatalf("ShouldReview(5) = (%v, %q), want interval review", required, reason)
	}
}
