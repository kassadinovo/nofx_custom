package trader

import (
	"nofx/kernel"
	"nofx/logger"
	"nofx/store"
)

// enforceScaleOut checks all open positions against configured ladder take-profit levels
// and partially closes positions that have reached each step. Runs before AI decision.
func (at *AutoTrader) enforceScaleOut(ctx *kernel.Context) {
	rc := at.config.StrategyConfig.RiskControl
	if !rc.EnableScaleOut || rc.ScaleOutPreset == "none" {
		return
	}

	steps := at.resolveScaleOutSteps(rc)
	if len(steps) == 0 {
		return
	}

	positions, err := at.trader.GetPositions()
	if err != nil {
		at.logWarnf("failed to get positions for scale-out check: %v", err)
		return
	}

	for _, pos := range positions {
		symbol, _ := pos["symbol"].(string)
		side, _ := pos["side"].(string)
		entryPrice, _ := pos["entryPrice"].(float64)
		quantity, _ := pos["positionAmt"].(float64)
		markPrice, _ := pos["markPrice"].(float64)

		if symbol == "" || quantity == 0 || entryPrice <= 0 {
			continue
		}

		posKey := symbol + "_" + side
		at.scaleOutStateMutex.Lock()
		executedStep := at.scaleOutState[posKey]
		at.scaleOutStateMutex.Unlock()

		// Calculate unrealized PnL percentage
		var pnlPct float64
		if side == "long" {
			pnlPct = (markPrice - entryPrice) / entryPrice
		} else {
			pnlPct = (entryPrice - markPrice) / entryPrice
		}

		for i, step := range steps {
			stepNum := i + 1
			if stepNum <= executedStep {
				continue // Already executed this step
			}
			if pnlPct < step.Pct {
				continue // Not yet at this level
			}

			// Execute scale-out for this step
			closeQty := quantity * step.Qty
			if closeQty <= 0 {
				continue
			}

			at.logInfof("📐 SCALE-OUT step %d for %s %s: pnl %.2f%% >= %.2f%%, closing %.2f%% (qty %.4f)",
				stepNum, symbol, side, pnlPct*100, step.Pct*100, step.Qty*100, closeQty)

			var closeErr error
			switch side {
			case "long":
				_, closeErr = at.trader.CloseLong(symbol, closeQty)
			case "short":
				_, closeErr = at.trader.CloseShort(symbol, closeQty)
			}

			if closeErr != nil {
				at.logWarnf("❌ Scale-out step %d failed for %s %s: %v", stepNum, symbol, side, closeErr)
				continue
			}

			at.scaleOutStateMutex.Lock()
			at.scaleOutState[posKey] = stepNum
			at.scaleOutStateMutex.Unlock()

			at.logInfof("✓ Scale-out step %d executed for %s %s", stepNum, symbol, side)

			// After first step, move SL to breakeven if bracket orders are enabled
			if stepNum == 1 && rc.EnableBracketOrders {
				at.moveSLToBreakeven(symbol, side, quantity-closeQty, entryPrice)
			}

			break // Only execute one step per cycle
		}
	}
}

// resolveScaleOutSteps returns the effective scale-out steps based on preset or custom config.
func (at *AutoTrader) resolveScaleOutSteps(rc store.RiskControlConfig) []scaleOutStep {
	switch rc.ScaleOutPreset {
	case "conservative":
		return []scaleOutStep{{Pct: 0.02, Qty: 0.30}, {Pct: 0.05, Qty: 0.50}}
	case "moderate":
		return []scaleOutStep{{Pct: 0.02, Qty: 0.25}, {Pct: 0.05, Qty: 0.35}, {Pct: 0.10, Qty: 0.25}}
	case "aggressive":
		return []scaleOutStep{{Pct: 0.03, Qty: 0.30}, {Pct: 0.06, Qty: 0.40}, {Pct: 0.12, Qty: 0.20}}
	case "custom":
		var steps []scaleOutStep
		if rc.ScaleOutStep1Pct > 0 && rc.ScaleOutStep1Qty > 0 {
			steps = append(steps, scaleOutStep{Pct: rc.ScaleOutStep1Pct, Qty: rc.ScaleOutStep1Qty})
		}
		if rc.ScaleOutStep2Pct > 0 && rc.ScaleOutStep2Qty > 0 {
			steps = append(steps, scaleOutStep{Pct: rc.ScaleOutStep2Pct, Qty: rc.ScaleOutStep2Qty})
		}
		if rc.ScaleOutStep3Pct > 0 && rc.ScaleOutStep3Qty > 0 {
			steps = append(steps, scaleOutStep{Pct: rc.ScaleOutStep3Pct, Qty: rc.ScaleOutStep3Qty})
		}
		return steps
	default:
		return nil
	}
}

type scaleOutStep struct {
	Pct float64 // Profit percentage trigger (e.g. 0.02 = 2%)
	Qty float64 // Portion to close (0-1, e.g. 0.3 = 30%)
}

// moveSLToBreakeven cancels existing stop-loss and sets a new one at entry price.
func (at *AutoTrader) moveSLToBreakeven(symbol, side string, remainingQty, entryPrice float64) {
	if remainingQty <= 0 || entryPrice <= 0 {
		return
	}

	positionSide := "LONG"
	if side == "short" {
		positionSide = "SHORT"
	}

	if err := at.trader.CancelStopOrders(symbol); err != nil {
		logger.Infof("  ⚠️ Failed to cancel old SL for breakeven move: %v", err)
	}

	if err := at.trader.SetStopLoss(symbol, positionSide, remainingQty, entryPrice); err != nil {
		at.logWarnf("❌ Failed to move SL to breakeven for %s %s: %v", symbol, side, err)
	} else {
		at.logInfof("🛡 SL moved to breakeven for %s %s @ %.4f", symbol, side, entryPrice)
	}
}
