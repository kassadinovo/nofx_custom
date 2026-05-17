package trader

import (
	"fmt"
	"math"
	"nofx/kernel"
	"nofx/market"
	"nofx/store"
)

// applyQuantitativeVetoes filters out open-position decisions that fail
// code-level quantitative checks (RSI, momentum, consolidation, sharp move).
// This ensures bad signals are blocked regardless of AI judgment.
// Returns filtered decisions and a list of veto reason strings for logging.
func (at *AutoTrader) applyQuantitativeVetoes(decisions []kernel.Decision, marketDataMap map[string]*market.Data) ([]kernel.Decision, []string) {
	if len(decisions) == 0 || len(marketDataMap) == 0 {
		return decisions, nil
	}

	filtered := make([]kernel.Decision, 0, len(decisions))
	var vetoReasons []string
	for _, d := range decisions {
		// Only check open positions
		if d.Action != "open_long" && d.Action != "open_short" {
			filtered = append(filtered, d)
			continue
		}

		data, ok := marketDataMap[d.Symbol]
		if !ok {
			// No market data available, let it through (AI decision stands)
			filtered = append(filtered, d)
			continue
		}

		vetoReason := at.checkQuantitativeVetoes(d, data)
		if vetoReason != "" {
			reason := fmt.Sprintf("🚫 Veto: %s %s — %s", d.Action, d.Symbol, vetoReason)
			at.logWarnf(reason)
			vetoReasons = append(vetoReasons, reason)
			continue
		}

		filtered = append(filtered, d)
	}

	return filtered, vetoReasons
}

// checkQuantitativeVetoes checks all quantitative veto conditions for a single decision.
// Returns empty string if OK, or a reason string if blocked.
func (at *AutoTrader) checkQuantitativeVetoes(d kernel.Decision, data *market.Data) string {
	isLong := d.Action == "open_long"

	// Get veto config (use defaults if not configured)
	veto := at.config.StrategyConfig.RiskControl.QuantitativeVeto

	// 1. Signal strength check: count timeframes with strong MACD signals
	if cfg := veto.SignalStrength; cfg.Enabled {
		macdThresholdPct := cfg.Threshold
		if macdThresholdPct <= 0 {
			macdThresholdPct = 0.05
		}
		strongCount, _ := countStrongSignals(data, macdThresholdPct)
		threshold := cfg.Value
		if threshold <= 0 {
			threshold = 2
		}
		blocked := float64(strongCount) < threshold
		if cfg.Invert {
			blocked = !blocked
		}
		if blocked {
			return fmt.Sprintf("signal too weak: only %d/%.0f timeframes with strong MACD", strongCount, threshold)
		}
	}

	// 2. Direction conflict: check if scored timeframes disagree on direction
	if cfg := veto.DirectionConflict; cfg.Enabled {
		macdThresholdPct := veto.SignalStrength.Threshold
		if macdThresholdPct <= 0 {
			macdThresholdPct = 0.05
		}
		_, dirConflict := countStrongSignals(data, macdThresholdPct)
		if dirConflict {
			return "direction conflict: timeframes disagree on trend direction"
		}
	}

	// 3. RSI check (range: min ≤ RSI ≤ max)
	if cfg := veto.RSI; cfg.Enabled {
		if rsi, ok := getRSI15m(data); ok {
			min, max := cfg.Min, cfg.Max
			if min == 0 {
				min = 30
			}
			if max == 0 {
				max = 70
			}
			outside := rsi < min || rsi > max
			if cfg.Invert {
				outside = !outside
			}
			if outside {
				return fmt.Sprintf("RSI(15M)=%.1f outside [%.0f-%.0f]", rsi, min, max)
			}
		}
	}

	// 4. Momentum distance from 1H EMA20 (range: min ≤ momentum ≤ max)
	// Note: min=0 is valid (block only positive deviation), so use joint check for defaults.
	if cfg := veto.Momentum; cfg.Enabled {
		if momentum, ok := getMomentumFromEMA20(data); ok {
			min, max := cfg.Min, cfg.Max
			if min == 0 && max == 0 {
				min, max = -3, 3
			}
			outside := momentum < min || momentum > max
			if cfg.Invert {
				outside = !outside
			}
			if outside {
				return fmt.Sprintf("momentum=%.2f%% outside [%.1f%%, %.1f%%]", momentum, min, max)
			}
		}
	}

	// 5. Bollinger Band width on 15m (threshold: width < value → block)
	if cfg := veto.BollingerWidth; cfg.Enabled {
		if bandWidth, ok := getBollingerBandWidth(data); ok {
			threshold := cfg.Value
			if threshold <= 0 {
				threshold = 0.3
			}
			blocked := bandWidth < threshold
			if cfg.Invert {
				blocked = !blocked
			}
			if blocked {
				return fmt.Sprintf("Bollinger width=%.2f%% threshold=%.2f%%", bandWidth, threshold)
			}
		}
	}

	// 6. Sharp move cooldown: check last 5 candles on configured timeframe
	// Default: block longs on sharp rally (change > threshold), block shorts on sharp drop (change < -threshold)
	if cfg := veto.SharpMove; cfg.Enabled {
		tf := cfg.Timeframe
		if tf == "" {
			tf = "15m"
		}
		if change, ok := getRecentPriceChange(data, tf); ok {
			threshold := cfg.Value
			if threshold <= 0 {
				threshold = 1.5
			}
			blocked := false
			if isLong && change > threshold {
				blocked = true
			} else if !isLong && change < -threshold {
				blocked = true
			}
			if cfg.Invert {
				blocked = !blocked
			}
			if blocked {
				return fmt.Sprintf("sharp move %.2f%% (threshold ±%.2f%%)", change, threshold)
			}
		}
	}

	return ""
}

// GetVetoConfig returns the effective veto config, falling back to defaults.
func (at *AutoTrader) GetVetoConfig() store.QuantitativeVetoConfig {
	if at.config.StrategyConfig == nil {
		return store.DefaultQuantitativeVeto()
	}
	return at.config.StrategyConfig.RiskControl.QuantitativeVeto
}

// getRSI15m extracts the latest RSI7 value from 15m timeframe data
func getRSI15m(data *market.Data) (float64, bool) {
	td, ok := data.TimeframeData["15m"]
	if !ok || len(td.RSI7Values) == 0 {
		return 0, false
	}
	return td.RSI7Values[len(td.RSI7Values)-1], true
}

// getMomentumFromEMA20 calculates price distance from 1H EMA20 as percentage
func getMomentumFromEMA20(data *market.Data) (float64, bool) {
	td, ok := data.TimeframeData["1h"]
	if !ok || len(td.EMA20Values) == 0 || data.CurrentPrice <= 0 {
		return 0, false
	}
	ema20 := td.EMA20Values[len(td.EMA20Values)-1]
	if ema20 <= 0 {
		return 0, false
	}
	return (data.CurrentPrice - ema20) / ema20 * 100, true
}

// getBollingerBandWidth calculates 20-period Bollinger Band width on 15m as percentage
func getBollingerBandWidth(data *market.Data) (float64, bool) {
	td, ok := data.TimeframeData["15m"]
	if !ok || len(td.Klines) < 20 {
		return 0, false
	}

	klines := td.Klines
	n := len(klines)
	sum := 0.0
	for i := n - 20; i < n; i++ {
		sum += klines[i].Close
	}
	sma := sum / 20.0
	if sma <= 0 {
		return 0, false
	}

	variance := 0.0
	for i := n - 20; i < n; i++ {
		diff := klines[i].Close - sma
		variance += diff * diff
	}
	stdDev := math.Sqrt(variance / 20.0)
	bandWidth := (4.0 * stdDev) / sma * 100 // (upper-lower)/middle as percentage

	return bandWidth, true
}

// getRecentPriceChange calculates price change over last 5 candles on the given timeframe
func getRecentPriceChange(data *market.Data, timeframe string) (float64, bool) {
	td, ok := data.TimeframeData[timeframe]
	if !ok || len(td.Klines) < 5 {
		return 0, false
	}

	klines := td.Klines
	n := len(klines)
	if klines[n-5].Close <= 0 {
		return 0, false
	}
	change := (klines[n-1].Close - klines[n-5].Close) / klines[n-5].Close * 100
	return change, true
}

// countStrongSignals counts how many timeframes (1H, 15M, 1M) have strong MACD signals
// and checks for direction conflict among scored timeframes.
// A signal is "strong" if MACD exceeds macdThresholdPct% of price (e.g. 0.05 = 0.05%).
func countStrongSignals(data *market.Data, macdThresholdPct float64) (int, bool) {
	if data.CurrentPrice <= 0 {
		return 0, false
	}

	strongCount := 0
	scoredDirs := make([]int, 0, 3)

	for _, tf := range []string{"4h", "1h", "15m"} {
		td, ok := data.TimeframeData[tf]
		if !ok || len(td.MACDValues) == 0 {
			continue
		}

		macd := td.MACDValues[len(td.MACDValues)-1]
		macdThreshold := data.CurrentPrice * (macdThresholdPct / 100) // e.g. 0.05% → price * 0.0005

		// Only count as strong if MACD exceeds noise threshold
		if macd > macdThreshold {
			strongCount++
			scoredDirs = append(scoredDirs, 1) // bullish
		} else if macd < -macdThreshold {
			strongCount++
			scoredDirs = append(scoredDirs, -1) // bearish
		}
		// If MACD is within noise threshold, don't count this timeframe
	}

	// Check for direction conflict among scored timeframes
	dirConflict := false
	if len(scoredDirs) >= 2 {
		pos := 0
		neg := 0
		for _, d := range scoredDirs {
			if d > 0 {
				pos++
			} else if d < 0 {
				neg++
			}
		}
		dirConflict = pos > 0 && neg > 0
	}

	return strongCount, dirConflict
}
