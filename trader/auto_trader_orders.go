package trader

import (
	"fmt"
	"nofx/kernel"
	"nofx/logger"
	"nofx/market"
	"nofx/store"
	"time"
)

// buildEntrySignals builds entry signal snapshot from decision and market data for position recording.
// actualAction is the executed action (may differ from decision.Action when ReverseOperation is true).
func (at *AutoTrader) buildEntrySignals(decision *kernel.Decision, md *market.Data, actualAction string) *positionEntrySignals {
	if md == nil {
		return nil
	}

	signals := &positionEntrySignals{
		StopLoss:   decision.StopLoss,
		TakeProfit: decision.TakeProfit,
	}

	isLong := actualAction == "open_long"

	// Calculate SL/TP if not provided by AI (same logic as setBracketOrders)
	rc := at.config.StrategyConfig.RiskControl
	if signals.StopLoss <= 0 {
		if td, ok := md.TimeframeData["15m"]; ok && td.ATR14 > 0 && md.CurrentPrice > 0 {
			atrStopPct := (td.ATR14 / md.CurrentPrice) * 1.5
			if atrStopPct < 0.0075 {
				atrStopPct = 0.0075
			}
			if atrStopPct > 0.03 {
				atrStopPct = 0.03
			}
			if isLong {
				signals.StopLoss = md.CurrentPrice * (1 - atrStopPct)
			} else {
				signals.StopLoss = md.CurrentPrice * (1 + atrStopPct)
			}
		}
		if signals.StopLoss <= 0 && rc.DefaultStopLossPct > 0 && md.CurrentPrice > 0 {
			if isLong {
				signals.StopLoss = md.CurrentPrice * (1 - rc.DefaultStopLossPct)
			} else {
				signals.StopLoss = md.CurrentPrice * (1 + rc.DefaultStopLossPct)
			}
		}
	}
	if signals.TakeProfit <= 0 && rc.DefaultTakeProfitPct > 0 && md.CurrentPrice > 0 {
		if isLong {
			signals.TakeProfit = md.CurrentPrice * (1 + rc.DefaultTakeProfitPct)
		} else {
			signals.TakeProfit = md.CurrentPrice * (1 - rc.DefaultTakeProfitPct)
		}
	}

	// Entry signal values from market data
	signals.RSI = md.CurrentRSI7
	if td1h, ok := md.TimeframeData["1h"]; ok {
		if len(td1h.MACDValues) > 0 {
			signals.MACD = td1h.MACDValues[len(td1h.MACDValues)-1]
		}
		if len(td1h.EMA20Values) > 0 {
			signals.EMA20 = td1h.EMA20Values[len(td1h.EMA20Values)-1]
		}
	}
	if td15m, ok := md.TimeframeData["15m"]; ok {
		signals.ATR14 = td15m.ATR14
	}

	return signals
}

// executeDecisionWithRecord executes AI decision and records detailed information
func (at *AutoTrader) executeDecisionWithRecord(decision *kernel.Decision, actionRecord *store.DecisionAction) error {
	action := decision.Action
	if at.config.ReverseOperation {
		switch action {
		case "open_long":
			action = "open_short"
		case "open_short":
			action = "open_long"
		case "close_long":
			action = "close_short"
		case "close_short":
			action = "close_long"
		}
	}

	switch action {
	case "open_long":
		return at.executeOpenLongWithRecord(decision, actionRecord)
	case "open_short":
		return at.executeOpenShortWithRecord(decision, actionRecord)
	case "close_long":
		return at.executeCloseLongWithRecord(decision, actionRecord)
	case "close_short":
		return at.executeCloseShortWithRecord(decision, actionRecord)
	case "hold", "wait":
		// No execution needed, just record
		return nil
	default:
		return fmt.Errorf("unknown action: %s", action)
	}
}

// executeOpenLongWithRecord executes open long position and records detailed information
func (at *AutoTrader) executeOpenLongWithRecord(decision *kernel.Decision, actionRecord *store.DecisionAction) error {
	logger.Infof("  📈 Open long: %s", decision.Symbol)

	// ⚠️ Get current positions for multiple checks
	positions, err := at.trader.GetPositions()
	if err != nil {
		return fmt.Errorf("failed to get positions: %w", err)
	}

	// [CODE ENFORCED] Check max positions limit
	if err := at.enforceMaxPositions(len(positions)); err != nil {
		return err
	}

	// Check if there's already a position in the same symbol and direction
	for _, pos := range positions {
		if pos["symbol"] == decision.Symbol && pos["side"] == "long" {
			return fmt.Errorf("❌ %s already has long position, close it first", decision.Symbol)
		}
	}

	// Get current price
	marketData, err := market.GetWithExchange(decision.Symbol, at.exchange)
	if err != nil {
		return err
	}

	// Get balance (needed for multiple checks)
	balance, err := at.trader.GetBalance()
	if err != nil {
		return fmt.Errorf("failed to get account balance: %w", err)
	}
	availableBalance := 0.0
	if avail, ok := balance["availableBalance"].(float64); ok {
		availableBalance = avail
	}

	// Get equity for position value ratio check
	equity := 0.0
	if eq, ok := balance["totalEquity"].(float64); ok && eq > 0 {
		equity = eq
	} else if eq, ok := balance["totalWalletBalance"].(float64); ok && eq > 0 {
		equity = eq
	} else {
		equity = availableBalance // Fallback to available balance
	}

	// [CODE ENFORCED] Position Value Ratio Check: position_value <= equity × ratio
	adjustedPositionSize, wasCapped := at.enforcePositionValueRatio(decision.PositionSizeUSD, equity, decision.Symbol)
	if wasCapped {
		decision.PositionSizeUSD = adjustedPositionSize
	}

	// ⚠️ Auto-adjust position size if insufficient margin
	// Formula: totalRequired = positionSize/leverage + positionSize*0.001 + positionSize/leverage*0.01
	//        = positionSize * (1.01/leverage + 0.001)
	marginFactor := 1.01/float64(decision.Leverage) + 0.001
	maxAffordablePositionSize := availableBalance / marginFactor

	actualPositionSize := decision.PositionSizeUSD
	if actualPositionSize > maxAffordablePositionSize {
		// Use 98% of max to leave buffer for price fluctuation
		adjustedSize := maxAffordablePositionSize * 0.98
		logger.Infof("  ⚠️ Position size %.2f exceeds max affordable %.2f, auto-reducing to %.2f",
			actualPositionSize, maxAffordablePositionSize, adjustedSize)
		actualPositionSize = adjustedSize
		decision.PositionSizeUSD = actualPositionSize
	}

	// [CODE ENFORCED] Minimum position size check
	if err := at.enforceMinPositionSize(decision.PositionSizeUSD); err != nil {
		return err
	}

	// Calculate quantity with adjusted position size
	quantity := actualPositionSize / marketData.CurrentPrice
	actionRecord.Quantity = quantity
	actionRecord.Price = marketData.CurrentPrice

	// Set margin mode
	if err := at.trader.SetMarginMode(decision.Symbol, at.config.IsCrossMargin); err != nil {
		logger.Infof("  ⚠️ Failed to set margin mode: %v", err)
		// Continue execution, doesn't affect trading
	}

	// Open position
	order, err := at.trader.OpenLong(decision.Symbol, quantity, decision.Leverage)
	if err != nil {
		return err
	}

	// Record order ID
	if orderID, ok := order["orderId"].(int64); ok {
		actionRecord.OrderID = orderID
	}

	logger.Infof("  ✓ Position opened successfully, order ID: %v, quantity: %.4f", order["orderId"], quantity)

	// Build entry signal snapshot for position recording
	signals := at.buildEntrySignals(decision, marketData, "open_long")

	// Record order to database and poll for confirmation
	at.recordAndConfirmOrder(order, decision.Symbol, "open_long", quantity, marketData.CurrentPrice, decision.Leverage, 0, signals)

	// Record position opening time
	posKey := decision.Symbol + "_long"
	at.positionFirstSeenTime[posKey] = time.Now().UnixMilli()

	// Set bracket orders (stop-loss + take-profit) if enabled
	at.setBracketOrders(decision, "LONG", quantity, marketData.CurrentPrice)

	return nil
}

// executeOpenShortWithRecord executes open short position and records detailed information
func (at *AutoTrader) executeOpenShortWithRecord(decision *kernel.Decision, actionRecord *store.DecisionAction) error {
	logger.Infof("  📉 Open short: %s", decision.Symbol)

	// ⚠️ Get current positions for multiple checks
	positions, err := at.trader.GetPositions()
	if err != nil {
		return fmt.Errorf("failed to get positions: %w", err)
	}

	// [CODE ENFORCED] Check max positions limit
	if err := at.enforceMaxPositions(len(positions)); err != nil {
		return err
	}

	// Check if there's already a position in the same symbol and direction
	for _, pos := range positions {
		if pos["symbol"] == decision.Symbol && pos["side"] == "short" {
			return fmt.Errorf("❌ %s already has short position, close it first", decision.Symbol)
		}
	}

	// Get current price
	marketData, err := market.GetWithExchange(decision.Symbol, at.exchange)
	if err != nil {
		return err
	}

	// Get balance (needed for multiple checks)
	balance, err := at.trader.GetBalance()
	if err != nil {
		return fmt.Errorf("failed to get account balance: %w", err)
	}
	availableBalance := 0.0
	if avail, ok := balance["availableBalance"].(float64); ok {
		availableBalance = avail
	}

	// Get equity for position value ratio check
	equity := 0.0
	if eq, ok := balance["totalEquity"].(float64); ok && eq > 0 {
		equity = eq
	} else if eq, ok := balance["totalWalletBalance"].(float64); ok && eq > 0 {
		equity = eq
	} else {
		equity = availableBalance // Fallback to available balance
	}

	// [CODE ENFORCED] Position Value Ratio Check: position_value <= equity × ratio
	adjustedPositionSize, wasCapped := at.enforcePositionValueRatio(decision.PositionSizeUSD, equity, decision.Symbol)
	if wasCapped {
		decision.PositionSizeUSD = adjustedPositionSize
	}

	// ⚠️ Auto-adjust position size if insufficient margin
	// Formula: totalRequired = positionSize/leverage + positionSize*0.001 + positionSize/leverage*0.01
	//        = positionSize * (1.01/leverage + 0.001)
	marginFactor := 1.01/float64(decision.Leverage) + 0.001
	maxAffordablePositionSize := availableBalance / marginFactor

	actualPositionSize := decision.PositionSizeUSD
	if actualPositionSize > maxAffordablePositionSize {
		// Use 98% of max to leave buffer for price fluctuation
		adjustedSize := maxAffordablePositionSize * 0.98
		logger.Infof("  ⚠️ Position size %.2f exceeds max affordable %.2f, auto-reducing to %.2f",
			actualPositionSize, maxAffordablePositionSize, adjustedSize)
		actualPositionSize = adjustedSize
		decision.PositionSizeUSD = actualPositionSize
	}

	// [CODE ENFORCED] Minimum position size check
	if err := at.enforceMinPositionSize(decision.PositionSizeUSD); err != nil {
		return err
	}

	// Calculate quantity with adjusted position size
	quantity := actualPositionSize / marketData.CurrentPrice
	actionRecord.Quantity = quantity
	actionRecord.Price = marketData.CurrentPrice

	// Set margin mode
	if err := at.trader.SetMarginMode(decision.Symbol, at.config.IsCrossMargin); err != nil {
		logger.Infof("  ⚠️ Failed to set margin mode: %v", err)
		// Continue execution, doesn't affect trading
	}

	// Open position
	order, err := at.trader.OpenShort(decision.Symbol, quantity, decision.Leverage)
	if err != nil {
		return err
	}

	// Record order ID
	if orderID, ok := order["orderId"].(int64); ok {
		actionRecord.OrderID = orderID
	}

	logger.Infof("  ✓ Position opened successfully, order ID: %v, quantity: %.4f", order["orderId"], quantity)

	// Build entry signal snapshot for position recording
	signals := at.buildEntrySignals(decision, marketData, "open_short")

	// Record order to database and poll for confirmation
	at.recordAndConfirmOrder(order, decision.Symbol, "open_short", quantity, marketData.CurrentPrice, decision.Leverage, 0, signals)

	// Record position opening time
	posKey := decision.Symbol + "_short"
	at.positionFirstSeenTime[posKey] = time.Now().UnixMilli()

	// Set bracket orders (stop-loss + take-profit) if enabled
	at.setBracketOrders(decision, "SHORT", quantity, marketData.CurrentPrice)

	return nil
}

// executeCloseLongWithRecord executes close long position and records detailed information
func (at *AutoTrader) executeCloseLongWithRecord(decision *kernel.Decision, actionRecord *store.DecisionAction) error {
	logger.Infof("  🔄 Close long: %s", decision.Symbol)

	// Get current price
	marketData, err := market.GetWithExchange(decision.Symbol, at.exchange)
	if err != nil {
		return err
	}
	actionRecord.Price = marketData.CurrentPrice

	// Normalize symbol for database lookup
	normalizedSymbol := market.Normalize(decision.Symbol)

	// Get entry price and quantity - prioritize local database for accurate quantity
	var entryPrice float64
	var quantity float64

	// First try to get from local database (more accurate for quantity)
	if at.store != nil {
		if openPos, err := at.store.Position().GetOpenPositionBySymbol(at.id, normalizedSymbol, "LONG"); err == nil && openPos != nil {
			quantity = openPos.Quantity
			entryPrice = openPos.EntryPrice
			logger.Infof("  📊 Using local position data: qty=%.8f, entry=%.2f", quantity, entryPrice)
		}
	}

	// Fallback to exchange API if local data not found
	if quantity == 0 {
		positions, err := at.trader.GetPositions()
		if err == nil {
			for _, pos := range positions {
				if pos["symbol"] == decision.Symbol && pos["side"] == "long" {
					if ep, ok := pos["entryPrice"].(float64); ok {
						entryPrice = ep
					}
					if amt, ok := pos["positionAmt"].(float64); ok && amt > 0 {
						quantity = amt
					}
					break
				}
			}
		}
		logger.Infof("  📊 Using exchange position data: qty=%.8f, entry=%.2f", quantity, entryPrice)
	}

	// Cancel bracket orders before closing to avoid orphaned orders
	at.cancelBracketOrders(decision.Symbol)

	// Close position
	order, err := at.trader.CloseLong(decision.Symbol, 0) // 0 = close all
	if err != nil {
		return err
	}

	// Record order ID
	if orderID, ok := order["orderId"].(int64); ok {
		actionRecord.OrderID = orderID
	}

	// Record order to database and poll for confirmation
	at.recordAndConfirmOrder(order, decision.Symbol, "close_long", quantity, marketData.CurrentPrice, 0, entryPrice, nil)

	logger.Infof("  ✓ Position closed successfully")
	return nil
}

// executeCloseShortWithRecord executes close short position and records detailed information
func (at *AutoTrader) executeCloseShortWithRecord(decision *kernel.Decision, actionRecord *store.DecisionAction) error {
	logger.Infof("  🔄 Close short: %s", decision.Symbol)

	// Get current price
	marketData, err := market.GetWithExchange(decision.Symbol, at.exchange)
	if err != nil {
		return err
	}
	actionRecord.Price = marketData.CurrentPrice

	// Normalize symbol for database lookup
	normalizedSymbol := market.Normalize(decision.Symbol)

	// Get entry price and quantity - prioritize local database for accurate quantity
	var entryPrice float64
	var quantity float64

	// First try to get from local database (more accurate for quantity)
	if at.store != nil {
		if openPos, err := at.store.Position().GetOpenPositionBySymbol(at.id, normalizedSymbol, "SHORT"); err == nil && openPos != nil {
			quantity = openPos.Quantity
			entryPrice = openPos.EntryPrice
			logger.Infof("  📊 Using local position data: qty=%.8f, entry=%.2f", quantity, entryPrice)
		}
	}

	// Fallback to exchange API if local data not found
	if quantity == 0 {
		positions, err := at.trader.GetPositions()
		if err == nil {
			for _, pos := range positions {
				if pos["symbol"] == decision.Symbol && pos["side"] == "short" {
					if ep, ok := pos["entryPrice"].(float64); ok {
						entryPrice = ep
					}
					if amt, ok := pos["positionAmt"].(float64); ok {
						quantity = -amt // positionAmt is negative for short
					}
					break
				}
			}
		}
		logger.Infof("  📊 Using exchange position data: qty=%.8f, entry=%.2f", quantity, entryPrice)
	}

	// Cancel bracket orders before closing to avoid orphaned orders
	at.cancelBracketOrders(decision.Symbol)

	// Close position
	order, err := at.trader.CloseShort(decision.Symbol, 0) // 0 = close all
	if err != nil {
		return err
	}

	// Record order ID
	if orderID, ok := order["orderId"].(int64); ok {
		actionRecord.OrderID = orderID
	}

	// Record order to database and poll for confirmation
	at.recordAndConfirmOrder(order, decision.Symbol, "close_short", quantity, marketData.CurrentPrice, 0, entryPrice, nil)

	logger.Infof("  ✓ Position closed successfully")
	return nil
}

// setBracketOrders places stop-loss and take-profit orders on the exchange when
// bracket orders are enabled in the strategy config. Uses AI-provided values if
// available, otherwise falls back to ATR-based dynamic stop or default percentages.
func (at *AutoTrader) setBracketOrders(decision *kernel.Decision, positionSide string, quantity, entryPrice float64) {
	rc := at.config.StrategyConfig.RiskControl
	if !rc.EnableBracketOrders {
		return
	}

	// Determine stop-loss price
	stopLossPrice := decision.StopLoss
	if stopLossPrice <= 0 {
		// ATR14(15M) dynamic stop (code-level, AI does not compute this)
		if md, err := market.GetWithTimeframes(decision.Symbol, []string{"15m"}, "15m", 20); err == nil {
			if td, ok := md.TimeframeData["15m"]; ok && td.ATR14 > 0 && entryPrice > 0 {
				atrStopPct := (td.ATR14 / entryPrice) * 1.5
				// Clamp to [0.75%, 3.0%]
				if atrStopPct < 0.0075 {
					atrStopPct = 0.0075
				}
				if atrStopPct > 0.03 {
					atrStopPct = 0.03
				}
				if positionSide == "LONG" {
					stopLossPrice = entryPrice * (1 - atrStopPct)
				} else {
					stopLossPrice = entryPrice * (1 + atrStopPct)
				}
				at.logInfof("📐 ATR stop on %s: ATR14=%.4f ratio=%.2f%% clamped=[0.75%%,3.0%%] → SL=%.4f",
					decision.Symbol, td.ATR14, atrStopPct*100, stopLossPrice)
			}
		}
		// Fallback to default percentage if ATR not available
		if stopLossPrice <= 0 && rc.DefaultStopLossPct > 0 {
			if positionSide == "LONG" {
				stopLossPrice = entryPrice * (1 - rc.DefaultStopLossPct)
			} else {
				stopLossPrice = entryPrice * (1 + rc.DefaultStopLossPct)
			}
		}
	}

	// Determine take-profit price
	takeProfitPrice := decision.TakeProfit
	if takeProfitPrice <= 0 && rc.DefaultTakeProfitPct > 0 {
		if positionSide == "LONG" {
			takeProfitPrice = entryPrice * (1 + rc.DefaultTakeProfitPct)
		} else {
			takeProfitPrice = entryPrice * (1 - rc.DefaultTakeProfitPct)
		}
	}

	if stopLossPrice > 0 {
		if err := at.trader.SetStopLoss(decision.Symbol, positionSide, quantity, stopLossPrice); err != nil {
			logger.Infof("  ⚠ Failed to set stop loss: %v", err)
		} else {
			at.logInfof("🛡 Bracket SL set for %s %s @ %.4f", decision.Symbol, positionSide, stopLossPrice)
		}
	}

	if takeProfitPrice > 0 {
		if err := at.trader.SetTakeProfit(decision.Symbol, positionSide, quantity, takeProfitPrice); err != nil {
			logger.Infof("  ⚠ Failed to set take profit: %v", err)
		} else {
			at.logInfof("🎯 Bracket TP set for %s %s @ %.4f", decision.Symbol, positionSide, takeProfitPrice)
		}
	}
}

// cancelBracketOrders cancels existing stop-loss and take-profit orders for a symbol.
func (at *AutoTrader) cancelBracketOrders(symbol string) {
	if err := at.trader.CancelStopOrders(symbol); err != nil {
		logger.Infof("  ⚠ Failed to cancel bracket orders for %s: %v", symbol, err)
	}
}
