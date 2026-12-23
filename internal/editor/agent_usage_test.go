package editor

import (
	"blueline/internal/agent"
	"blueline/internal/agentchat"
	"testing"
	"time"
)

func TestFormatTokens(t *testing.T) {
	for n, want := range map[int64]string{0: "0", 950: "950", 41_200: "41.2k", 200_000: "200k", 999_990: "1M", 1_234_567: "1.2M"} {
		if got := formatTokens(n); got != want {
			t.Errorf("formatTokens(%d) = %q, want %q", n, got, want)
		}
	}
}

func TestFormatCost(t *testing.T) {
	for _, tc := range []struct {
		cost     float64
		currency string
		want     string
	}{
		{0.31, "USD", "$0.31"}, {2.84, "EUR", "2.84 EUR"}, {0.004, "USD", "<$0.01"}, {0.004, "EUR", "<0.01 EUR"}, {0, "USD", "$0.00"},
	} {
		if got := formatCost(tc.cost, tc.currency); got != tc.want {
			t.Errorf("formatCost(%v, %q) = %q, want %q", tc.cost, tc.currency, got, tc.want)
		}
	}
}

func TestReplyFooterShowsOnlyWhatWasReported(t *testing.T) {
	at := time.Now()
	for _, tc := range []struct {
		name    string
		message agentchat.Message
		want    string
	}{
		{"all", agentchat.Message{At: at, Usage: agent.Usage{InputTokens: 30_000, OutputTokens: 11_200, Cost: 0.31, Currency: "USD"}}, "when · 41.2k tokens · $0.31"},
		{"tokens only", agentchat.Message{At: at, Usage: agent.Usage{InputTokens: 900, OutputTokens: 50}}, "when · 950 tokens"},
		{"cost only", agentchat.Message{At: at, Usage: agent.Usage{Cost: 1, Currency: "USD"}}, "when · $1.00"},
		{"no usage", agentchat.Message{At: at}, "when"},
		{"no time", agentchat.Message{Usage: agent.Usage{InputTokens: 2000}}, "2k tokens"},
		{"nothing", agentchat.Message{}, ""},
	} {
		if got := replyFooterText(&tc.message, "when"); got != tc.want {
			t.Errorf("%s: footer %q, want %q", tc.name, got, tc.want)
		}
	}
}

func TestMeterShowsWhatIsKnown(t *testing.T) {
	for _, tc := range []struct {
		name  string
		usage agent.Usage
		want  string
	}{
		{"context window", agent.Usage{InputTokens: 5, ContextUsed: 76_400, ContextSize: 200_000}, "Context 38% full"},
		{"tokens only", agent.Usage{InputTokens: 412_600, OutputTokens: 38_400}, "451k tokens used"},
		{"nothing", agent.Usage{}, ""},
	} {
		if got := meterLabel(tc.usage); got != tc.want {
			t.Errorf("%s: label %q, want %q", tc.name, got, tc.want)
		}
	}
}
