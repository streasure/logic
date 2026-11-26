package logic

import (
	"strconv"
	"testing"
)

// TestJoinGroup_SessionCap 每会话组数有界：超上限新组拒绝（返回 0）且不创建
// 组条目；幂等重入已有组不受上限影响；腾出名额后新组可入。
func TestJoinGroup_SessionCap(t *testing.T) {
	s := NewServer()
	const sid = "sess-1"
	for i := 0; i < maxGroupsPerSession; i++ {
		if got := s.JoinGroup("g-"+strconv.Itoa(i), sid); got != 1 {
			t.Fatalf("join g-%d = %d, want 1", i, got)
		}
	}
	// 超上限：新组拒绝
	if got := s.JoinGroup("g-overflow", sid); got != 0 {
		t.Fatalf("overflow join = %d, want 0", got)
	}
	if _, ok := s.groups["g-overflow"]; ok {
		t.Fatal("rejected group must not be created")
	}
	// 幂等重入已有组不占名额，不受上限影响
	if got := s.JoinGroup("g-0", sid); got != 1 {
		t.Fatalf("rejoin g-0 = %d, want 1", got)
	}
	// 腾出名额后新组可入
	if got := s.LeaveGroup("g-0", sid); got != 0 {
		t.Fatalf("leave g-0 = %d, want 0", got)
	}
	if got := s.JoinGroup("g-after-leave", sid); got != 1 {
		t.Fatalf("join after leave = %d, want 1", got)
	}
	// 另一会话不受他人上限影响
	if got := s.JoinGroup("g-other", "sess-2"); got != 1 {
		t.Fatalf("other session join = %d, want 1", got)
	}
}
