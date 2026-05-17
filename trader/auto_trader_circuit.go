package trader

import (
	"nofx/kernel"
	"time"
)

// checkCircuitBreaker evaluates whether account equity has dropped beyond the configured
// threshold from its historical peak. If so, it pauses the trader for the cooldown period.
// This runs AFTER buildTradingContext so that current equity is known.
func (at *AutoTrader) checkCircuitBreaker(ctx *kernel.Context) {
	rc := at.config.StrategyConfig.RiskControl
	if rc.CircuitBreakerPct <= 0 {
		return
	}

	currentEquity := ctx.Account.TotalEquity
	if currentEquity <= 0 {
		return
	}

	at.peakEquityMutex.Lock()
	defer at.peakEquityMutex.Unlock()

	// Update peak equity if current is higher
	if currentEquity > at.peakEquity {
		at.peakEquity = currentEquity
		// If we were in circuit breaker and recovered to a new peak, clear the flag
		if at.circuitBreakerTriggered {
			at.circuitBreakerTriggered = false
			at.logInfof("✅ Circuit breaker reset — new peak equity: %.2f", at.peakEquity)
		}
		return
	}

	// Check if we're still in cooldown
	if at.circuitBreakerTriggered && time.Now().Before(at.circuitBreakerUntil) {
		remaining := time.Until(at.circuitBreakerUntil)
		at.logWarnf("🔒 Circuit breaker active: %.0f min remaining (cooldown)", remaining.Minutes())
		return
	}

	// If cooldown expired, allow normal operation but keep checking
	if at.circuitBreakerTriggered && time.Now().After(at.circuitBreakerUntil) {
		at.circuitBreakerTriggered = false
		at.logInfof("✅ Circuit breaker cooldown expired, resuming normal trading")
	}

	// Evaluate drawdown from peak
	if at.peakEquity <= 0 {
		return
	}

	drawdown := (at.peakEquity - currentEquity) / at.peakEquity
	if drawdown >= rc.CircuitBreakerPct {
		cooldown := time.Duration(rc.CircuitBreakerCooldownMinutes) * time.Minute
		if cooldown <= 0 {
			cooldown = 60 * time.Minute
		}
		at.circuitBreakerTriggered = true
		at.circuitBreakerUntil = time.Now().Add(cooldown)
		at.logWarnf("🚨 CIRCUIT BREAKER TRIGGERED: equity dropped %.2f%% from peak %.2f to %.2f (threshold %.2f%%). Pausing new positions for %.0f min",
			drawdown*100, at.peakEquity, currentEquity, rc.CircuitBreakerPct*100, cooldown.Minutes())
	}
}

// isCircuitBreakerActive returns true if the circuit breaker is currently in effect,
// meaning new positions should not be opened.
func (at *AutoTrader) isCircuitBreakerActive() bool {
	at.peakEquityMutex.RLock()
	defer at.peakEquityMutex.RUnlock()

	if !at.circuitBreakerTriggered {
		return false
	}
	return time.Now().Before(at.circuitBreakerUntil)
}

// checkConsecutiveLosses evaluates recent closed trades and triggers a cooldown if
// too many consecutive losing trades are detected.
func (at *AutoTrader) checkConsecutiveLosses() {
	rc := at.config.StrategyConfig.RiskControl
	if rc.ConsecutiveLossLimit <= 0 {
		return
	}

	// Check if we're still in cooldown
	if at.consecutiveLossCircuitActive {
		if time.Now().Before(at.consecutiveLossCircuitUntil) {
			remaining := time.Until(at.consecutiveLossCircuitUntil)
			at.logWarnf("🔒 Consecutive loss circuit active: %.0f min remaining", remaining.Minutes())
			return
		}
		// Cooldown expired
		at.consecutiveLossCircuitActive = false
		at.logInfof("✅ Consecutive loss circuit cooldown expired, resuming normal trading")
	}

	if at.store == nil {
		return
	}

	// Fetch recent closed trades to count consecutive losses
	trades, err := at.store.Position().GetRecentTrades(at.id, rc.ConsecutiveLossLimit+3)
	if err != nil {
		return
	}

	cooldown := time.Duration(rc.ConsecutiveLossCooldownMinutes) * time.Minute
	if cooldown <= 0 {
		cooldown = 120 * time.Minute
	}
	cutoffTime := time.Now().Add(-cooldown).Unix()

	consecutiveLosses := 0
	for _, trade := range trades {
		// Ignore trades outside the cooldown window to prevent stale losses from retriggering after restart
		if trade.ExitTime > 0 && trade.ExitTime < cutoffTime {
			continue
		}
		if trade.RealizedPnL < 0 {
			consecutiveLosses++
		} else {
			break // Stop at first win
		}
	}

	if consecutiveLosses >= rc.ConsecutiveLossLimit {
		at.consecutiveLossCircuitActive = true
		at.consecutiveLossCircuitUntil = time.Now().Add(cooldown)
		at.logWarnf("🚨 CONSECUTIVE LOSS CIRCUIT TRIGGERED: %d losing trades in a row (limit %d). Pausing new positions for %.0f min",
			consecutiveLosses, rc.ConsecutiveLossLimit, cooldown.Minutes())
	}
}

// isConsecutiveLossCircuitActive returns true if the consecutive loss circuit is in effect.
func (at *AutoTrader) isConsecutiveLossCircuitActive() bool {
	if !at.consecutiveLossCircuitActive {
		return false
	}
	return time.Now().Before(at.consecutiveLossCircuitUntil)
}
