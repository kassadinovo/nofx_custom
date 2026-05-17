package trader

import (
	"fmt"
	"nofx/backtest"
	"nofx/kernel"
	"nofx/logger"
	"nofx/market"
	"time"
)

// enforceHardStops checks all open positions against hard stop-loss rules and
// force-closes any that trigger. This runs BEFORE the AI decision each cycle.
func (at *AutoTrader) enforceHardStops(ctx *kernel.Context) error {
	rc := at.config.StrategyConfig.RiskControl
	if rc.HardStopLossPct <= 0 && rc.TrailingStopDeviationPct <= 0 && rc.TimeStopHours <= 0 && rc.DailyLossLimitPct <= 0 {
		return nil
	}

	// Get current positions
	positions, err := at.trader.GetPositions()
	if err != nil {
		return fmt.Errorf("failed to get positions for hard stop check: %w", err)
	}

	// Daily loss limit check (account-level, not position-level)
	if rc.DailyLossLimitPct > 0 {
		at.checkHardStopDailyLossLimit(ctx, rc.DailyLossLimitPct)
	}

	for _, pos := range positions {
		symbol, _ := pos["symbol"].(string)
		side, _ := pos["side"].(string)
		entryPrice, _ := pos["entryPrice"].(float64)
		quantity, _ := pos["positionAmt"].(float64)
		markPrice, _ := pos["markPrice"].(float64)
		unrealizedPnLPct, _ := pos["unrealizedProfit"].(float64)

		if symbol == "" || quantity == 0 {
			continue
		}

		// Normalize unrealized PnL percentage to decimal
		// Some exchanges return as percentage (e.g. 5.2), others as decimal (0.052)
		pnlPct := unrealizedPnLPct
		if pnlPct > 10 || pnlPct < -10 {
			pnlPct = pnlPct / 100
		}

		reason := ""

		// 1. Hard stop-loss
		if rc.HardStopLossPct > 0 && pnlPct <= -rc.HardStopLossPct {
			reason = fmt.Sprintf("hard stop-loss triggered (%.2f%% <= -%.2f%%)", pnlPct*100, rc.HardStopLossPct*100)
		}

		// 2. Trailing stop (from peak unrealized PnL)
		if rc.TrailingStopDeviationPct > 0 && pnlPct > 0 {
			peakPct := at.getPeakPnLPct(symbol, side, pnlPct)
			if peakPct > 0 && pnlPct <= peakPct-rc.TrailingStopDeviationPct {
				reason = fmt.Sprintf("trailing stop triggered (peak %.2f%%, current %.2f%%, dev %.2f%%)",
					peakPct*100, pnlPct*100, rc.TrailingStopDeviationPct*100)
			}
		}

		// 3. Time stop
		if rc.TimeStopHours > 0 && pnlPct < 0 {
			if at.isTimeStopTriggered(symbol, side, entryPrice, rc.TimeStopHours) {
				reason = fmt.Sprintf("time stop triggered (>%.1fh without profit)", rc.TimeStopHours)
			}
		}

		if reason != "" {
			at.logWarnf("⛔ HARD STOP: %s %s — %s", symbol, side, reason)
			if orderResult, err := at.forceClosePosition(symbol, side); err != nil {
				at.logErrorf("❌ Failed to force-close %s %s: %v", symbol, side, err)
			} else {
				at.logInfof("✓ Force-closed %s %s due to hard stop", symbol, side)
				if at.store != nil {
					normalizedSymbol := market.Normalize(symbol)
					entryPriceDB := 0.0
					if openPos, err := at.store.Position().GetOpenPositionBySymbol(at.id, normalizedSymbol, sideToPositionSide(side)); err == nil && openPos != nil {
						entryPriceDB = openPos.EntryPrice
						quantity = openPos.Quantity
					}
					closeAction := "close_long"
					if side == "short" {
						closeAction = "close_short"
					}
					at.recordAndConfirmOrder(orderResult, symbol, closeAction, quantity, markPrice, 0, entryPriceDB, nil)
				}
			}
		}
	}

	return nil
}

// getPeakPnLPct retrieves the historical peak unrealized PnL percentage for a position.
// Uses an in-memory cache keyed by "symbol_side". Updates the cache when current is higher.
func (at *AutoTrader) getPeakPnLPct(symbol, side string, currentPct float64) float64 {
	key := symbol + "_" + side
	at.peakPnLCacheMutex.Lock()
	defer at.peakPnLCacheMutex.Unlock()

	if at.peakPnLCache == nil {
		at.peakPnLCache = make(map[string]float64)
	}

	peak, exists := at.peakPnLCache[key]
	if !exists || currentPct > peak {
		at.peakPnLCache[key] = currentPct
		return currentPct
	}
	return peak
}

// isTimeStopTriggered checks if a position has been held longer than the time-stop threshold
// without being in profit.
func (at *AutoTrader) isTimeStopTriggered(symbol, side string, entryPrice, timeStopHours float64) bool {
	if at.store == nil {
		return false
	}

	normalizedSymbol := market.Normalize(symbol)
	openPos, err := at.store.Position().GetOpenPositionBySymbol(at.id, normalizedSymbol, side)
	if err != nil || openPos == nil {
		return false
	}

	holdDuration := time.Since(time.UnixMilli(openPos.EntryTime))
	return holdDuration.Hours() >= timeStopHours
}

// checkHardStopDailyLossLimit checks if daily realized loss exceeds the limit. If so, it pauses
// the trader from opening new positions for the remainder of the day.
func (at *AutoTrader) checkHardStopDailyLossLimit(ctx *kernel.Context, limitPct float64) {
	if at.store == nil {
		return
	}

	// Calculate today's realized PnL from closed positions
	todayStart := time.Now().UTC().Truncate(24 * time.Hour)
	positions, err := at.store.Position().GetClosedPositions(at.id, 200)
	if err != nil {
		return
	}

	var dailyPnL float64
	for _, pos := range positions {
		exitTime := time.UnixMilli(pos.ExitTime)
		if exitTime.After(todayStart) && pos.RealizedPnL < 0 {
			dailyPnL += pos.RealizedPnL
		}
	}

	equity := ctx.Account.TotalEquity
	if equity <= 0 {
		return
	}

	lossPct := -dailyPnL / equity
	if lossPct >= limitPct {
		at.logWarnf("🚫 DAILY LOSS LIMIT HIT: %.2f%% (limit %.2f%%). Pausing trader until tomorrow.", lossPct*100, limitPct*100)
		at.safeMode = true
		at.safeModeReason = "daily_loss_limit"
		// Schedule auto-resume at midnight UTC
		timeUntilMidnight := time.Until(todayStart.Add(24 * time.Hour))
		go func() {
			time.Sleep(timeUntilMidnight)
			at.safeMode = false
			at.safeModeReason = ""
			at.logInfof("✅ Daily loss limit reset, resuming normal trading")
		}()
	}
}

// forceClosePosition immediately closes a position at market price, bypassing AI decision.
// Returns the order result for callers that need to record the trade.
func (at *AutoTrader) forceClosePosition(symbol, side string) (map[string]interface{}, error) {
	// Cancel bracket orders first to avoid orphaned conditional orders
	if err := at.trader.CancelStopOrders(symbol); err != nil {
		logger.Infof("  ⚠ Failed to cancel bracket orders for %s: %v", symbol, err)
	}

	var order map[string]interface{}
	var err error
	switch side {
	case "long":
		order, err = at.trader.CloseLong(symbol, 0) // 0 = close all
	case "short":
		order, err = at.trader.CloseShort(symbol, 0)
	default:
		return nil, fmt.Errorf("unknown side: %s", side)
	}
	return order, err
}

// enforceSimulationSLTP checks simulation positions against their stored
// stop-loss / take-profit prices and closes any that have been triggered.
// Unlike exchange bracket orders (which are no-ops for SimTrader), this runs
// at the AutoTrader level so the close goes through the recording pipeline.
func (at *AutoTrader) enforceSimulationSLTP() {
	sim, ok := at.trader.(*backtest.SimTrader)
	if !ok {
		return // not a simulation trader, nothing to do
	}

	positions, err := at.trader.GetPositions()
	if err != nil {
		return
	}

	for _, pos := range positions {
		symbol, _ := pos["symbol"].(string)
		side, _ := pos["side"].(string)
		markPrice, _ := pos["markPrice"].(float64)
		quantity, _ := pos["positionAmt"].(float64)

		if symbol == "" || markPrice <= 0 {
			continue
		}

		slPrice := sim.GetStopLossPrice(symbol, side)
		tpPrice := sim.GetTakeProfitPrice(symbol, side)
		if slPrice <= 0 && tpPrice <= 0 {
			continue
		}

		triggered := ""
		if side == "long" {
			if slPrice > 0 && markPrice <= slPrice {
				triggered = fmt.Sprintf("SL hit: mark %.4f <= SL %.4f", markPrice, slPrice)
			} else if tpPrice > 0 && markPrice >= tpPrice {
				triggered = fmt.Sprintf("TP hit: mark %.4f >= TP %.4f", markPrice, tpPrice)
			}
		} else { // short
			if slPrice > 0 && markPrice >= slPrice {
				triggered = fmt.Sprintf("SL hit: mark %.4f >= SL %.4f", markPrice, slPrice)
			} else if tpPrice > 0 && markPrice <= tpPrice {
				triggered = fmt.Sprintf("TP hit: mark %.4f <= TP %.4f", markPrice, tpPrice)
			}
		}

		if triggered == "" {
			continue
		}

		at.logWarnf("🎯 Simulation %s %s — %s", symbol, side, triggered)

		// Close via normal execution path so order/position records are updated
		var orderResult map[string]interface{}
		var closeErr error
		if side == "long" {
			orderResult, closeErr = at.trader.CloseLong(symbol, 0)
		} else {
			orderResult, closeErr = at.trader.CloseShort(symbol, 0)
		}

		if closeErr != nil {
			at.logErrorf("❌ Failed to close %s %s on SL/TP trigger: %v", symbol, side, closeErr)
			continue
		}

		at.logInfof("✓ Closed %s %s via simulation SL/TP", symbol, side)

		// Record order and update position status
		if at.store != nil {
			normalizedSymbol := market.Normalize(symbol)
			entryPriceDB := 0.0
			if openPos, err := at.store.Position().GetOpenPositionBySymbol(at.id, normalizedSymbol, sideToPositionSide(side)); err == nil && openPos != nil {
				entryPriceDB = openPos.EntryPrice
				quantity = openPos.Quantity
			}
			closeAction := "close_long"
			if side == "short" {
				closeAction = "close_short"
			}
			at.recordAndConfirmOrder(orderResult, symbol, closeAction, quantity, markPrice, 0, entryPriceDB, nil)
		}

		// Sync SimulationBalance
		if at.store != nil && at.exchangeID != "" {
			if eq := sim.GetEquity(); eq > 0 {
				_ = at.store.Exchange().UpdateSimulationBalance(at.userID, at.exchangeID, eq)
			}
		}

		// Clear SL/TP from SimTrader
		sim.ClearSLTP(symbol, side)
	}
}

// sideToPositionSide converts "long"/"short" to "LONG"/"SHORT" for store queries
func sideToPositionSide(side string) string {
	if side == "long" {
		return "LONG"
	}
	return "SHORT"
}
