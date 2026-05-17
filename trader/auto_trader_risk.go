package trader

import (
	"fmt"
	"nofx/kernel"
	"nofx/logger"
	"nofx/market"
	"strings"
	"time"
)

// startDrawdownMonitor starts drawdown monitoring
func (at *AutoTrader) startDrawdownMonitor() {
	at.monitorWg.Add(1)
	go func() {
		defer at.monitorWg.Done()

		ticker := time.NewTicker(1 * time.Minute) // Check every minute
		defer ticker.Stop()

		logger.Info("📊 Started position drawdown monitoring (check every minute)")

		for {
			select {
			case <-ticker.C:
				at.checkPositionDrawdown()
			case <-at.stopMonitorCh:
				logger.Info("⏹ Stopped position drawdown monitoring")
				return
			}
		}
	}()
}

// checkPositionDrawdown checks position drawdown situation
func (at *AutoTrader) checkPositionDrawdown() {
	// Get current positions
	positions, err := at.trader.GetPositions()
	if err != nil {
		logger.Infof("❌ Drawdown monitoring: failed to get positions: %v", err)
		return
	}

	for _, pos := range positions {
		symbol := pos["symbol"].(string)
		side := pos["side"].(string)
		entryPrice := pos["entryPrice"].(float64)
		markPrice := pos["markPrice"].(float64)
		quantity := pos["positionAmt"].(float64)
		if quantity < 0 {
			quantity = -quantity // Short position quantity is negative, convert to positive
		}

		// Guard: skip if entry price is zero (prevents division by zero panic)
		if entryPrice <= 0 {
			logger.Warnf("⚠️ Drawdown monitoring: %s %s has zero entry price, skipping", symbol, side)
			continue
		}

		// Calculate current P&L percentage
		leverage := 10 // Default value
		if lev, ok := pos["leverage"].(float64); ok {
			leverage = int(lev)
		}

		var currentPnLPct float64
		if side == "long" {
			currentPnLPct = ((markPrice - entryPrice) / entryPrice) * float64(leverage) * 100
		} else {
			currentPnLPct = ((entryPrice - markPrice) / entryPrice) * float64(leverage) * 100
		}

		// Construct unique position identifier (distinguish long/short)
		posKey := symbol + "_" + side

		// Get historical peak profit for this position
		at.peakPnLCacheMutex.RLock()
		peakPnLPct, exists := at.peakPnLCache[posKey]
		at.peakPnLCacheMutex.RUnlock()

		if !exists {
			// If no historical peak record, use current P&L as initial value
			peakPnLPct = currentPnLPct
			at.UpdatePeakPnL(symbol, side, currentPnLPct)
		} else {
			// Update peak cache
			at.UpdatePeakPnL(symbol, side, currentPnLPct)
		}

		// Calculate drawdown (magnitude of decline from peak)
		var drawdownPct float64
		if peakPnLPct > 0 && currentPnLPct < peakPnLPct {
			drawdownPct = ((peakPnLPct - currentPnLPct) / peakPnLPct) * 100
		}

		// Check close position condition: profit > 5% and drawdown >= 40%
		if currentPnLPct > 5.0 && drawdownPct >= 40.0 {
			logger.Infof("🚨 Drawdown close position condition triggered: %s %s | Current profit: %.2f%% | Peak profit: %.2f%% | Drawdown: %.2f%%",
				symbol, side, currentPnLPct, peakPnLPct, drawdownPct)

			// Execute close position
			if orderResult, err := at.emergencyClosePosition(symbol, side); err != nil {
				logger.Infof("❌ Drawdown close position failed (%s %s): %v", symbol, side, err)
			} else {
				logger.Infof("✅ Drawdown close position succeeded: %s %s", symbol, side)
				// Clear cache for this position after closing
				at.ClearPeakPnLCache(symbol, side)
				// Record the position close in trade history
				if at.store != nil {
					normalizedSymbol := market.Normalize(symbol)
					entryPriceDB := 0.0
					qty := quantity
					if openPos, err := at.store.Position().GetOpenPositionBySymbol(at.id, normalizedSymbol, sideToPositionSide(side)); err == nil && openPos != nil {
						entryPriceDB = openPos.EntryPrice
						qty = openPos.Quantity
					}
					closeAction := "close_long"
					if side == "short" {
						closeAction = "close_short"
					}
					at.recordAndConfirmOrder(orderResult, symbol, closeAction, qty, markPrice, 0, entryPriceDB, nil)
				}
			}
		} else if currentPnLPct > 5.0 {
			// Record situations close to close position condition (for debugging)
			logger.Infof("📊 Drawdown monitoring: %s %s | Profit: %.2f%% | Peak: %.2f%% | Drawdown: %.2f%%",
				symbol, side, currentPnLPct, peakPnLPct, drawdownPct)
		}
	}
}

// emergencyClosePosition emergency close position function
func (at *AutoTrader) emergencyClosePosition(symbol, side string) (map[string]interface{}, error) {
	switch side {
	case "long":
		order, err := at.trader.CloseLong(symbol, 0) // 0 = close all
		if err != nil {
			return nil, err
		}
		logger.Infof("✅ Emergency close long position succeeded, order ID: %v", order["orderId"])
		return order, nil
	case "short":
		order, err := at.trader.CloseShort(symbol, 0) // 0 = close all
		if err != nil {
			return nil, err
		}
		logger.Infof("✅ Emergency close short position succeeded, order ID: %v", order["orderId"])
		return order, nil
	default:
		return nil, fmt.Errorf("unknown position direction: %s", side)
	}
}

// GetPeakPnLCache gets peak profit cache
func (at *AutoTrader) GetPeakPnLCache() map[string]float64 {
	at.peakPnLCacheMutex.RLock()
	defer at.peakPnLCacheMutex.RUnlock()

	// Return a copy of the cache
	cache := make(map[string]float64)
	for k, v := range at.peakPnLCache {
		cache[k] = v
	}
	return cache
}

// UpdatePeakPnL updates peak profit cache
func (at *AutoTrader) UpdatePeakPnL(symbol, side string, currentPnLPct float64) {
	at.peakPnLCacheMutex.Lock()
	defer at.peakPnLCacheMutex.Unlock()

	posKey := symbol + "_" + side
	if peak, exists := at.peakPnLCache[posKey]; exists {
		// Update peak (if long, take larger value; if short, currentPnLPct is negative, also compare)
		if currentPnLPct > peak {
			at.peakPnLCache[posKey] = currentPnLPct
		}
	} else {
		// First time recording
		at.peakPnLCache[posKey] = currentPnLPct
	}
}

// ClearPeakPnLCache clears peak cache for specified position
func (at *AutoTrader) ClearPeakPnLCache(symbol, side string) {
	at.peakPnLCacheMutex.Lock()
	defer at.peakPnLCacheMutex.Unlock()

	posKey := symbol + "_" + side
	delete(at.peakPnLCache, posKey)
}

// ============================================================================
// Risk Control Helpers
// ============================================================================

// isBTCETH checks if a symbol is BTC or ETH
func isBTCETH(symbol string) bool {
	symbol = strings.ToUpper(symbol)
	return strings.HasPrefix(symbol, "BTC") || strings.HasPrefix(symbol, "ETH")
}

// enforcePositionValueRatio checks and enforces position value ratio limits (CODE ENFORCED)
// Returns the adjusted position size (capped if necessary) and whether the position was capped
// positionSizeUSD: the original position size in USD
// equity: the account equity
// symbol: the trading symbol
func (at *AutoTrader) enforcePositionValueRatio(positionSizeUSD float64, equity float64, symbol string) (float64, bool) {
	if at.config.StrategyConfig == nil {
		return positionSizeUSD, false
	}

	riskControl := at.config.StrategyConfig.RiskControl

	// Get the appropriate position value ratio limit
	var maxPositionValueRatio float64
	if isBTCETH(symbol) {
		maxPositionValueRatio = riskControl.BTCETHMaxPositionValueRatio
		if maxPositionValueRatio <= 0 {
			maxPositionValueRatio = 5.0 // Default: 5x for BTC/ETH
		}
	} else {
		maxPositionValueRatio = riskControl.AltcoinMaxPositionValueRatio
		if maxPositionValueRatio <= 0 {
			maxPositionValueRatio = 1.0 // Default: 1x for altcoins
		}
	}

	// Calculate max allowed position value = equity × ratio
	maxPositionValue := equity * maxPositionValueRatio

	// Check if position size exceeds limit
	if positionSizeUSD > maxPositionValue {
		logger.Infof("  ⚠️ [RISK CONTROL] Position %.2f USDT exceeds limit (equity %.2f × %.1fx = %.2f USDT max for %s), capping",
			positionSizeUSD, equity, maxPositionValueRatio, maxPositionValue, symbol)
		return maxPositionValue, true
	}

	return positionSizeUSD, false
}

// enforceMinPositionSize checks minimum position size (CODE ENFORCED)
func (at *AutoTrader) enforceMinPositionSize(positionSizeUSD float64) error {
	if at.config.StrategyConfig == nil {
		return nil
	}

	minSize := at.config.StrategyConfig.RiskControl.MinPositionSize
	if minSize <= 0 {
		minSize = 12 // Default: 12 USDT
	}

	if positionSizeUSD < minSize {
		return fmt.Errorf("❌ [RISK CONTROL] Position %.2f USDT below minimum (%.2f USDT)", positionSizeUSD, minSize)
	}
	return nil
}

// enforceMaxPositions checks maximum positions count (CODE ENFORCED)
func (at *AutoTrader) enforceMaxPositions(currentPositionCount int) error {
	if at.config.StrategyConfig == nil {
		return nil
	}

	maxPositions := at.config.StrategyConfig.RiskControl.MaxPositions
	if maxPositions <= 0 {
		maxPositions = 3 // Default: 3 positions
	}

	if currentPositionCount >= maxPositions {
		return fmt.Errorf("❌ [RISK CONTROL] Already at max positions (%d/%d)", currentPositionCount, maxPositions)
	}
	return nil
}

// applyTrendAlignment adjusts position size based on 24h price direction alignment.
// 顺势 (trade aligns with 24h trend): no reduction.
// 逆势 (trade opposes 24h trend): reduce to 0.3x.
// Multipliers are code-enforced, not in the prompt, to avoid AI hallucination.
func (at *AutoTrader) applyTrendAlignment(positionSizeUSD float64, action string, priceChange24h float64) float64 {
	if positionSizeUSD <= 0 {
		return positionSizeUSD
	}

	// Determine if the trade is 顺(同向) or 逆(反向) the 24h price direction
	isCounterTrend := false
	switch action {
	case "open_long":
		isCounterTrend = priceChange24h < 0 // Price falling → trying to long → 逆势
	case "open_short":
		isCounterTrend = priceChange24h > 0 // Price rising → trying to short → 逆势
	}

	if isCounterTrend {
		const counterTrendFactor = 0.3
		adjusted := positionSizeUSD * counterTrendFactor
		at.logInfof("  📐 逆势缩仓: %s USDT %.2f → %.2f (24h=%+.2f%%, factor=%.1f)",
			action, positionSizeUSD, adjusted, priceChange24h, counterTrendFactor)
		return adjusted
	}

	return positionSizeUSD
}

// enforceTrendDecay checks open positions for trend decay and force-closes if trend has reversed.
// Conditions (all use local trend analysis, not AI scoring):
// 1. 趋势评分跌至0分 + 持仓 > 10分钟 → 退出（趋势已消失）
// 2. 连续两周期0分 → 退出（确认的趋势消亡）
func (at *AutoTrader) enforceTrendDecay(ctx *kernel.Context) {
	if ctx == nil || len(ctx.MarketDataMap) == 0 || at.store == nil {
		return
	}

	positions, err := at.trader.GetPositions()
	if err != nil {
		at.logWarnf("⚠️ Trend decay check: failed to get positions: %v", err)
		return
	}

	for _, pos := range positions {
		symbol, _ := pos["symbol"].(string)
		side, _ := pos["side"].(string)
		if symbol == "" || side == "" {
			continue
		}

		// Skip if no market data for this symbol
		md, ok := ctx.MarketDataMap[symbol]
		if !ok || md == nil {
			continue
		}

		// Compute current trend score (0-2 scale: 1H + 15M alignment)
		score := at.computeTrendScore(md, side)

		// Get hold duration
		posKey := symbol + "_" + side
		var holdMs int64
		if ts, exists := at.positionFirstSeenTime[posKey]; exists && ts > 0 {
			holdMs = time.Now().UnixMilli() - ts
		}

		holdMinutes := float64(holdMs) / 60000.0
		const minHoldForDecayExit = 10.0 // Only exit for trend decay if held > 10 min

		// Check trend history
		at.positionTrendMutex.Lock()
		prevScore, hasHistory := at.positionTrendHistory[posKey]
		at.positionTrendHistory[posKey] = score
		at.positionTrendMutex.Unlock()

		reason := ""
		if hasHistory && holdMinutes > minHoldForDecayExit {
			if score == 0 && prevScore == 0 {
				// Condition 2: zero score for 2 consecutive cycles
				reason = fmt.Sprintf("trend decay: 0 score for 2 cycles (hold=%.0fmin)", holdMinutes)
			} else if score == 0 && prevScore > 0 {
				// Condition 1: score dropped to 0
				reason = fmt.Sprintf("trend decay: score dropped %d→0 (hold=%.0fmin)", prevScore, holdMinutes)
			}
		}

		if reason != "" {
			at.logWarnf("⛔ TREND DECAY: %s %s — %s", symbol, side, reason)
			if orderResult, err := at.forceClosePosition(symbol, side); err != nil {
				at.logErrorf("❌ Trend decay close failed %s %s: %v", symbol, side, err)
			} else {
				at.logInfof("✓ Trend decay: force-closed %s %s", symbol, side)
				if at.store != nil {
					normalizedSymbol := market.Normalize(symbol)
					entryPriceDB := 0.0
					qty := 0.0
					if openPos, err := at.store.Position().GetOpenPositionBySymbol(at.id, normalizedSymbol, sideToPositionSide(side)); err == nil && openPos != nil {
						entryPriceDB = openPos.EntryPrice
						qty = openPos.Quantity
					}
					closeAction := "close_long"
					if side == "short" {
						closeAction = "close_short"
					}
					markPrice := md.CurrentPrice
					at.recordAndConfirmOrder(orderResult, symbol, closeAction, qty, markPrice, 0, entryPriceDB, nil)
				}
			}
		}
	}
}

// computeTrendScore calculates a simple 0-2 alignment score for a position side.
// 1H: price vs EMA20 direction alignment → +1
// 15M: MACD direction alignment → +1
// Returns 0 if neither supports the position, 1 if one supports, 2 if both support.
func (at *AutoTrader) computeTrendScore(md *market.Data, side string) int {
	score := 0

	// 1H trend: price vs EMA20
	if tf1h, ok := md.TimeframeData["1h"]; ok && len(tf1h.EMA20Values) > 0 {
		ema20 := tf1h.EMA20Values[len(tf1h.EMA20Values)-1]
		if md.CurrentPrice > ema20 && side == "long" {
			score++
		} else if md.CurrentPrice < ema20 && side == "short" {
			score++
		}
	}

	// 15M momentum: MACD direction
	if tf15m, ok := md.TimeframeData["15m"]; ok && len(tf15m.MACDValues) > 0 {
		macd := tf15m.MACDValues[len(tf15m.MACDValues)-1]
		if macd > 0 && side == "long" {
			score++
		} else if macd < 0 && side == "short" {
			score++
		}
	}

	return score
}

// getSideFromAction converts order action to side (BUY/SELL)
func getSideFromAction(action string) string {
	switch action {
	case "open_long", "close_short":
		return "BUY"
	case "open_short", "close_long":
		return "SELL"
	default:
		return "BUY"
	}
}
