package session

import (
	"blueline/internal/ble"
	"fmt"
	"testing"
	"time"
)

func TestAgentMarksStayBounded(t *testing.T) {
	s := New(ble.NewDocument())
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
