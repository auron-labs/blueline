package session

import (
	"fmt"
	"penpoc/internal/pen"
	"testing"
	"time"
)

func TestAgentMarksStayBounded(t *testing.T) {
	s := New(pen.NewDocument())
	for i := range 500 {
		s.MarkAgent(true, fmt.Sprintf("n%d", i))
	}
	live, _ := s.LiveAgentMarks(time.Now())
	if len(live) == 0 || len(live) >= 500 {
		t.Fatalf("marks = %d, want a bounded number", len(live))
	}
	if live[len(live)-1].ID != "n499" {
		t.Fatal("the latest marks should be kept")
	}
}
