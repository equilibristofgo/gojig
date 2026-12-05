package metrics

import (
	"fmt"
	"strings"
	"sync"
	"time"
)

// UsageRecord tracks token usage and latency for a single LLM/SLM invocation
type UsageRecord struct {
	Service      string        `json:"service"` // "clef" or "qwen"
	Phase        string        `json:"phase"`   // "plan", "code_gen", "autofix", "tdd"
	PromptTokens int           `json:"prompt_tokens"`
	OutputTokens int           `json:"output_tokens"`
	TotalTokens  int           `json:"total_tokens"`
	Duration     time.Duration `json:"duration"`
}

// Tracker collects and aggregates usage metrics across the agent lifecycle
type Tracker struct {
	mu        sync.RWMutex
	startTime time.Time
	records   []UsageRecord
}

var DefaultTracker = NewTracker()

func NewTracker() *Tracker {
	return &Tracker{
		startTime: time.Now(),
		records:   make([]UsageRecord, 0),
	}
}

func (t *Tracker) Reset() {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.startTime = time.Now()
	t.records = make([]UsageRecord, 0)
}

func (t *Tracker) Record(service, phase string, promptTokens, outputTokens int, duration time.Duration) {
	t.mu.Lock()
	defer t.mu.Unlock()

	t.records = append(t.records, UsageRecord{
		Service:      service,
		Phase:        phase,
		PromptTokens: promptTokens,
		OutputTokens: outputTokens,
		TotalTokens:  promptTokens + outputTokens,
		Duration:     duration,
	})
}

// Summary provides aggregate metrics
type Summary struct {
	TotalDuration   time.Duration `json:"total_duration"`
	TotalCalls      int           `json:"total_calls"`
	TotalPromptToks int           `json:"total_prompt_tokens"`
	TotalOutputToks int           `json:"total_output_tokens"`
	TotalTokens     int           `json:"total_tokens"`
	ClefTokens      int           `json:"clef_tokens"`
	QwenPromptToks  int           `json:"qwen_prompt_tokens"`
	QwenOutputToks  int           `json:"qwen_output_tokens"`
	QwenTotalToks   int           `json:"qwen_total_tokens"`
	QwenDuration    time.Duration `json:"qwen_duration"`
	ClefDuration    time.Duration `json:"clef_duration"`
}

func (t *Tracker) GetSummary() Summary {
	t.mu.RLock()
	defer t.mu.RUnlock()

	s := Summary{
		TotalDuration: time.Since(t.startTime),
		TotalCalls:    len(t.records),
	}

	for _, r := range t.records {
		s.TotalPromptToks += r.PromptTokens
		s.TotalOutputToks += r.OutputTokens
		s.TotalTokens += r.TotalTokens

		if strings.EqualFold(r.Service, "clef") {
			s.ClefTokens += r.TotalTokens
			s.ClefDuration += r.Duration
		} else {
			s.QwenPromptToks += r.PromptTokens
			s.QwenOutputToks += r.OutputTokens
			s.QwenTotalToks += r.TotalTokens
			s.QwenDuration += r.Duration
		}
	}

	return s
}

// FormatSummary returns a terminal-friendly report
func (t *Tracker) FormatSummary() string {
	s := t.GetSummary()

	var sb strings.Builder
	sb.WriteString("\n=============================================================\n")
	sb.WriteString("📊 [TELEMETRY & TOKEN CONSUMPTION REPORT]\n")
	sb.WriteString("=============================================================\n")
	sb.WriteString(fmt.Sprintf("⏱️ Total Execution Time:   %v\n", s.TotalDuration.Round(10*time.Millisecond)))
	sb.WriteString(fmt.Sprintf("🔄 Total Invocations:      %d calls (Qwen: %v, Clef: %v)\n",
		s.TotalCalls, s.QwenDuration.Round(10*time.Millisecond), s.ClefDuration.Round(10*time.Millisecond)))
	sb.WriteString("-------------------------------------------------------------\n")
	sb.WriteString(fmt.Sprintf("🧠 System 1 (Clef-Flash 9B):   %d tokens (Input Decision)\n", s.ClefTokens))
	sb.WriteString(fmt.Sprintf("🤖 System 2 (Qwen-Coder 14B):  %d prompt + %d output = %d tokens\n",
		s.QwenPromptToks, s.QwenOutputToks, s.QwenTotalToks))
	sb.WriteString("-------------------------------------------------------------\n")
	sb.WriteString(fmt.Sprintf("💰 GRAND TOTAL:               %d TOKENS\n", s.TotalTokens))
	sb.WriteString("=============================================================\n")

	return sb.String()
}

