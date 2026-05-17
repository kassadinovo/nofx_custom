package trader

import (
	"math/rand"
	"nofx/kernel"
	"nofx/logger"
	"sync"
	"time"
)

// aiDecisionOutcome tracks the result of a single AI decision.
type aiDecisionOutcome struct {
	ResolvedAt time.Time
	Result     string // "win", "loss", "neutral"
	PnLPct     float64
}

// aiDecision records one AI trading decision.
type aiDecision struct {
	Timestamp   time.Time
	Symbol      string
	Action      string // e.g. "open_long", "open_short", "close", "hold"
	PromptVariant string // "a" or "b"
	EntryPrice  float64
	Resolved    bool
	Outcome     *aiDecisionOutcome
}

// aiQualityTracker tracks AI decisions, resolves outcomes, and computes win rates.
type aiQualityTracker struct {
	mu          sync.RWMutex
	decisions   []aiDecision
	windowSize  int
	threshold   float64
}

func newAIQualityTracker(windowSize int, threshold float64) *aiQualityTracker {
	if windowSize <= 0 {
		windowSize = 20
	}
	if threshold <= 0 {
		threshold = 40
	}
	return &aiQualityTracker{
		decisions:  make([]aiDecision, 0, windowSize),
		windowSize: windowSize,
		threshold:  threshold,
	}
}

// recordDecision logs a new AI decision.
func (t *aiQualityTracker) recordDecision(symbol, action, variant string, entryPrice float64) {
	t.mu.Lock()
	defer t.mu.Unlock()

	t.decisions = append(t.decisions, aiDecision{
		Timestamp:     time.Now(),
		Symbol:        symbol,
		Action:        action,
		PromptVariant: variant,
		EntryPrice:    entryPrice,
	})

	// Trim to window size (keep most recent)
	if len(t.decisions) > t.windowSize {
		t.decisions = t.decisions[len(t.decisions)-t.windowSize:]
	}
}

// resolveOutcomes evaluates unresolved open decisions against current prices.
// For decisions older than evalHorizon, we mark the outcome based on price movement.
func (t *aiQualityTracker) resolveOutcomes(prices map[string]float64, evalHorizon time.Duration) {
	if evalHorizon <= 0 {
		evalHorizon = 60 * time.Minute // default 1h
	}

	t.mu.Lock()
	defer t.mu.Unlock()

	now := time.Now()
	for i := range t.decisions {
		d := &t.decisions[i]
		if d.Resolved || d.EntryPrice <= 0 {
			continue
		}
		if d.Action != "open_long" && d.Action != "open_short" {
			continue
		}
		if now.Sub(d.Timestamp) < evalHorizon {
			continue
		}

		currentPrice, ok := prices[d.Symbol]
		if !ok || currentPrice <= 0 {
			continue
		}

		pnlPct := (currentPrice - d.EntryPrice) / d.EntryPrice
		if d.Action == "open_short" {
			pnlPct = -pnlPct
		}

		result := "neutral"
		if pnlPct > 0.005 {
			result = "win"
		} else if pnlPct < -0.005 {
			result = "loss"
		}

		d.Resolved = true
		d.Outcome = &aiDecisionOutcome{
			ResolvedAt: now,
			Result:     result,
			PnLPct:     pnlPct,
		}
	}
}

// winRate returns the overall win rate (0-100) and total evaluated decisions.
func (t *aiQualityTracker) winRate() (float64, int) {
	t.mu.RLock()
	defer t.mu.RUnlock()

	wins, total := 0, 0
	for _, d := range t.decisions {
		if !d.Resolved || d.Outcome == nil {
			continue
		}
		total++
		if d.Outcome.Result == "win" {
			wins++
		}
	}
	if total == 0 {
		return 0, 0
	}
	return float64(wins) / float64(total) * 100, total
}

// variantStats returns win rates and counts for variants A and B.
func (t *aiQualityTracker) variantStats() (aWinRate, bWinRate float64, aCount, bCount int) {
	t.mu.RLock()
	defer t.mu.RUnlock()

	var aWins, bWins int
	for _, d := range t.decisions {
		if !d.Resolved || d.Outcome == nil {
			continue
		}
		if d.PromptVariant == "b" {
			bCount++
			if d.Outcome.Result == "win" {
				bWins++
			}
		} else {
			aCount++
			if d.Outcome.Result == "win" {
				aWins++
			}
		}
	}
	if aCount > 0 {
		aWinRate = float64(aWins) / float64(aCount) * 100
	}
	if bCount > 0 {
		bWinRate = float64(bWins) / float64(bCount) * 100
	}
	return
}

// isDegraded returns true if the win rate is below the threshold and we have enough samples.
func (t *aiQualityTracker) isDegraded() bool {
	winRate, total := t.winRate()
	if total < t.windowSize/2 {
		return false // not enough samples
	}
	return winRate < t.threshold
}

// chooseABVariant randomly selects "a" or "b" based on splitRatio.
func chooseABVariant(splitRatio float64) string {
	if splitRatio <= 0 {
		return "a"
	}
	if splitRatio >= 1 {
		return "b"
	}
	if rand.Float64() < splitRatio {
		return "b"
	}
	return "a"
}

// logQualityReport prints a summary of AI quality metrics.
func (at *AutoTrader) logQualityReport() {
	if at.aiQualityTracker == nil {
		return
	}
	winRate, total := at.aiQualityTracker.winRate()
	if total == 0 {
		return
	}

	at.logInfof("🧠 AI quality: win rate %.1f%% over %d decisions (threshold %.1f%%)", winRate, total, at.aiQualityTracker.threshold)

	aWinRate, bWinRate, aCount, bCount := at.aiQualityTracker.variantStats()
	if aCount > 0 || bCount > 0 {
		at.logInfof("🧠 A/B stats: A=%.1f%% (%d) | B=%.1f%% (%d)", aWinRate, aCount, bWinRate, bCount)
	}

	if at.aiQualityTracker.isDegraded() {
		logger.Warnf("%s ⚠️ AI decision quality degraded — win rate %.1f%% below threshold %.1f%%",
			at.logTag(), winRate, at.aiQualityTracker.threshold)
	}
}

// extractActionsFromDecision parses the AI decision to find open actions.
// Returns a list of {symbol, action} pairs for tracking.
func extractActionsFromDecision(decision *kernel.FullDecision) []struct{ Symbol, Action string } {
	var actions []struct{ Symbol, Action string }
	if decision == nil {
		return actions
	}
	for _, d := range decision.Decisions {
		if d.Action == "open_long" || d.Action == "open_short" {
			actions = append(actions, struct{ Symbol, Action string }{d.Symbol, d.Action})
		}
	}
	return actions
}
