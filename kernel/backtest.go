package kernel

import (
	"encoding/json"
	"fmt"
	"nofx/backtest"
	"nofx/logger"
	"nofx/market"
	"nofx/mcp"
	"nofx/store"
	"sort"
	"sync"
	"time"
)

// BacktestConfig configures a backtest run
type BacktestConfig struct {
	Symbols        []string             `json:"symbols"`
	Timeframe      string               `json:"timeframe"`
	StartTime      time.Time            `json:"start_time"`
	EndTime        time.Time            `json:"end_time"`
	InitialBalance float64              `json:"initial_balance"`
	StrategyConfig store.StrategyConfig `json:"strategy_config"`
	SampleInterval int                  `json:"sample_interval"` // Call AI every N candles (default: 1)
	FeeRate        float64              `json:"fee_rate"`        // Default: 0.0006
}

// BacktestTrade represents a single simulated trade
type BacktestTrade struct {
	ID        int       `json:"id"`
	Timestamp time.Time `json:"timestamp"`
	Symbol    string    `json:"symbol"`
	Action    string    `json:"action"`
	Side      string    `json:"side"`
	Price     float64   `json:"price"`
	Quantity  float64   `json:"quantity"`
	Leverage  int       `json:"leverage"`
	PnL       float64   `json:"pnl"`
	Fee       float64   `json:"fee"`
	Equity    float64   `json:"equity"`
	Reason    string    `json:"reason"` // "ai", "hard_stop", "trailing_stop", "time_stop"
}

// BacktestResult contains the complete backtest output
type BacktestResult struct {
	Config         BacktestConfig  `json:"config"`
	StartTime      time.Time       `json:"start_time"`
	EndTime        time.Time       `json:"end_time"`
	InitialBalance float64         `json:"initial_balance"`
	FinalBalance   float64         `json:"final_balance"`
	FinalEquity    float64         `json:"final_equity"`
	TotalReturnPct float64         `json:"total_return_pct"`
	TotalTrades    int             `json:"total_trades"`
	WinningTrades  int             `json:"winning_trades"`
	LosingTrades   int             `json:"losing_trades"`
	WinRate        float64         `json:"win_rate"`
	MaxDrawdownPct float64         `json:"max_drawdown_pct"`
	SharpeRatio    float64         `json:"sharpe_ratio"`
	EquityCurve    []EquityPoint   `json:"equity_curve"`
	Trades         []BacktestTrade `json:"trades"`
	TradeLogJSON   []string        `json:"trade_log_json"`

	mu           sync.Mutex
	peakEquity   float64
	dailyReturns []float64
	tradeCounter int
}

// EquityPoint is a single point on the equity curve
type EquityPoint struct {
	Timestamp time.Time `json:"timestamp"`
	Equity    float64   `json:"equity"`
	Balance   float64   `json:"balance"`
}

// BacktestRunner runs a strategy against historical data
type BacktestRunner struct {
	config     BacktestConfig
	strategy   *StrategyEngine
	mcpClient  mcp.AIClient
	simTrader  *backtest.SimTrader
	result     *BacktestResult
	klines     map[string][]market.Kline // symbol -> historical klines
	priceCache map[string]float64        // current price for each symbol
}

// NewBacktestRunner creates a new backtest runner
func NewBacktestRunner(config BacktestConfig, mcpClient mcp.AIClient) *BacktestRunner {
	if config.SampleInterval <= 0 {
		config.SampleInterval = 1
	}
	if config.FeeRate <= 0 {
		config.FeeRate = 0.0006
	}

	return &BacktestRunner{
		config:    config,
		strategy:  NewStrategyEngine(&config.StrategyConfig),
		mcpClient: mcpClient,
		result: &BacktestResult{
			Config:         config,
			InitialBalance: config.InitialBalance,
			FinalBalance:   config.InitialBalance,
			FinalEquity:    config.InitialBalance,
			peakEquity:     config.InitialBalance,
			EquityCurve:    make([]EquityPoint, 0),
			Trades:         make([]BacktestTrade, 0),
			TradeLogJSON:   make([]string, 0),
		},
		klines:     make(map[string][]market.Kline),
		priceCache: make(map[string]float64),
	}
}

// FetchHistoricalData downloads kline data for all symbols
func (br *BacktestRunner) FetchHistoricalData() error {
	for _, symbol := range br.config.Symbols {
		kls, err := market.GetKlinesRange(symbol, br.config.Timeframe, br.config.StartTime, br.config.EndTime)
		if err != nil {
			return fmt.Errorf("failed to fetch klines for %s: %w", symbol, err)
		}
		if len(kls) == 0 {
			return fmt.Errorf("no kline data returned for %s", symbol)
		}
		br.klines[symbol] = kls
		logger.Infof("📊 Backtest: fetched %d klines for %s", len(kls), symbol)
	}
	return nil
}

// Run executes the backtest
func (br *BacktestRunner) Run() (*BacktestResult, error) {
	if len(br.klines) == 0 {
		if err := br.FetchHistoricalData(); err != nil {
			return nil, err
		}
	}

	// Build a unified timeline of all candle timestamps
	timeline := br.buildTimeline()
	if len(timeline) == 0 {
		return nil, fmt.Errorf("no historical data available")
	}

	br.result.StartTime = time.UnixMilli(timeline[0])
	br.result.EndTime = time.UnixMilli(timeline[len(timeline)-1])

	// Initialize sim trader with price oracle
	br.simTrader = backtest.NewSimTrader(br.config.InitialBalance, br.priceOracle)
	br.simTrader.SetFeeRate(br.config.FeeRate)

	logger.Infof("🚀 Backtest started: %d symbols, %d candles, balance=%.2f",
		len(br.config.Symbols), len(timeline), br.config.InitialBalance)

	// Run through each timestamp
	for i, ts := range timeline {
		br.step(time.UnixMilli(ts), i)
	}

	// Close any remaining positions at the final price
	br.closeAllPositions("backtest_end")

	// Finalize stats
	br.finalize()

	logger.Infof("✅ Backtest complete: return=%.2f%%, trades=%d, winrate=%.1f%%, maxdd=%.2f%%",
		br.result.TotalReturnPct, br.result.TotalTrades, br.result.WinRate*100, br.result.MaxDrawdownPct)

	return br.result, nil
}

// step runs one backtest step at the given timestamp
func (br *BacktestRunner) step(t time.Time, index int) {
	// Update price cache to current candle close prices
	for sym := range br.klines {
		price := br.getPriceAt(sym, t)
		if price > 0 {
			br.priceCache[sym] = price
		}
	}

	// Update sim trader position mark prices
	br.simTrader.UpdatePrices()

	// Record equity curve (sample every N candles to keep size reasonable)
	if index%10 == 0 {
		_, equity, _, _ := br.simTrader.GetTradeStats()
		br.result.mu.Lock()
		br.result.EquityCurve = append(br.result.EquityCurve, EquityPoint{
			Timestamp: t,
			Equity:    equity,
			Balance:   br.result.FinalBalance,
		})
		br.result.mu.Unlock()
	}

	// Only call AI at sample intervals
	if index%br.config.SampleInterval != 0 {
		return
	}

	// Build trading context
	ctx, err := br.buildContext(t)
	if err != nil {
		logger.Warnf("⚠️ Backtest: failed to build context: %v", err)
		return
	}

	// Enforce hard stops (same as live trading)
	if br.config.StrategyConfig.RiskControl.HardStopLossPct > 0 ||
		br.config.StrategyConfig.RiskControl.TrailingStopDeviationPct > 0 ||
		br.config.StrategyConfig.RiskControl.TimeStopHours > 0 {
		br.enforceHardStops(ctx, t)
	}

	// Get AI decision
	if br.mcpClient == nil {
		return
	}

	decision, err := GetFullDecisionWithStrategy(ctx, br.mcpClient, br.strategy, "balanced")
	if err != nil {
		logger.Warnf("⚠️ Backtest: AI call failed: %v", err)
		return
	}

	// Execute decisions
	for _, d := range decision.Decisions {
		br.executeDecision(d, t)
	}
}

// buildContext creates a simulated trading context for the backtest
func (br *BacktestRunner) buildContext(t time.Time) (*Context, error) {
	balance, _ := br.simTrader.GetBalance()
	totalEquity, _ := balance["totalEquity"].(float64)
	availableBalance, _ := balance["availableBalance"].(float64)

	positions, _ := br.simTrader.GetPositions()
	var positionInfos []PositionInfo
	for _, pos := range positions {
		symbol := pos["symbol"].(string)
		side := pos["side"].(string)
		entryPrice := pos["entryPrice"].(float64)
		markPrice := pos["markPrice"].(float64)
		qty := pos["positionAmt"].(float64)
		if qty < 0 {
			qty = -qty
		}
		unrealizedPnl := pos["unRealizedProfit"].(float64)
		leverage := int(pos["leverage"].(float64))

		marginUsed := (qty * markPrice) / float64(leverage)
		pnlPct := 0.0
		if marginUsed > 0 {
			pnlPct = (unrealizedPnl / marginUsed) * 100
		}

		positionInfos = append(positionInfos, PositionInfo{
			Symbol:           symbol,
			Side:             side,
			EntryPrice:       entryPrice,
			MarkPrice:        markPrice,
			Quantity:         qty,
			Leverage:         leverage,
			UnrealizedPnL:    unrealizedPnl,
			UnrealizedPnLPct: pnlPct,
			LiquidationPrice: 0,
			MarginUsed:       marginUsed,
		})
	}

	rc := br.config.StrategyConfig.RiskControl
	ctx := &Context{
		CurrentTime: t.UTC().Format("2006-01-02 15:04:05 UTC"),
		Account: AccountInfo{
			TotalEquity:      totalEquity,
			AvailableBalance: availableBalance,
			PositionCount:    len(positionInfos),
		},
		Positions:       positionInfos,
		BTCETHLeverage:  rc.BTCETHMaxLeverage,
		AltcoinLeverage: rc.AltcoinMaxLeverage,
	}

	// Build candidate coins from symbols list
	for _, sym := range br.config.Symbols {
		if br.priceCache[sym] > 0 {
			ctx.CandidateCoins = append(ctx.CandidateCoins, CandidateCoin{
				Symbol:  sym,
				Sources: []string{"backtest"},
			})
		}
	}

	// Build market data map from historical klines
	ctx.MarketDataMap = make(map[string]*market.Data)
	for sym, kls := range br.klines {
		data := br.buildMarketData(sym, kls, t)
		if data != nil {
			ctx.MarketDataMap[sym] = data
		}
	}

	return ctx, nil
}

// buildMarketData constructs market.Data from historical klines up to time t
func (br *BacktestRunner) buildMarketData(symbol string, kls []market.Kline, t time.Time) *market.Data {
	var bars []market.Kline
	cutoff := t.UnixMilli()
	for _, k := range kls {
		if k.CloseTime <= cutoff {
			bars = append(bars, k)
		}
	}
	if len(bars) == 0 {
		return nil
	}

	latest := bars[len(bars)-1]
	data := &market.Data{
		Symbol:       symbol,
		CurrentPrice: latest.Close,
	}

	// Build intraday series from recent bars
	if len(bars) >= 20 {
		start := len(bars) - 20
		intraday := &market.IntradayData{
			MidPrices: make([]float64, 0, 20),
		}
		for _, b := range bars[start:] {
			intraday.MidPrices = append(intraday.MidPrices, b.Close)
		}
		data.IntradaySeries = intraday
	}

	// Build longer-term context
	if len(bars) >= 50 {
		start := len(bars) - 50
		lt := &market.LongerTermData{}
		for _, b := range bars[start:] {
			lt.ATR14 += b.High - b.Low
		}
		lt.ATR14 /= float64(len(bars) - start)
		data.LongerTermContext = lt
	}

	// Simple EMA20
	if len(bars) >= 20 {
		data.CurrentEMA20 = calculateEMA(bars, 20)
	}

	// Simple RSI7
	if len(bars) >= 14 {
		data.CurrentRSI7 = calculateRSI(bars, 7)
	}

	return data
}

// executeDecision simulates executing a single AI decision
func (br *BacktestRunner) executeDecision(d Decision, t time.Time) {
	switch d.Action {
	case "open_long":
		price, _ := br.simTrader.GetPrice(d.Symbol)
		qty := d.PositionSizeUSD / price
		res, err := br.simTrader.OpenLong(d.Symbol, qty, d.Leverage)
		if err == nil {
			br.recordTrade(t, d.Symbol, d.Action, "long", res["price"].(float64), res["qty"].(float64), d.Leverage, 0, 0, "ai")
		}
	case "open_short":
		price, _ := br.simTrader.GetPrice(d.Symbol)
		qty := d.PositionSizeUSD / price
		res, err := br.simTrader.OpenShort(d.Symbol, qty, d.Leverage)
		if err == nil {
			br.recordTrade(t, d.Symbol, d.Action, "short", res["price"].(float64), res["qty"].(float64), d.Leverage, 0, 0, "ai")
		}
	case "close_long":
		res, err := br.simTrader.CloseLong(d.Symbol, 0)
		if err == nil {
			pnl := res["realizedPnl"].(float64)
			br.recordTrade(t, d.Symbol, d.Action, "long", res["price"].(float64), res["qty"].(float64), 0, pnl, 0, "ai")
		}
	case "close_short":
		res, err := br.simTrader.CloseShort(d.Symbol, 0)
		if err == nil {
			pnl := res["realizedPnl"].(float64)
			br.recordTrade(t, d.Symbol, d.Action, "short", res["price"].(float64), res["qty"].(float64), 0, pnl, 0, "ai")
		}
	}
}

// enforceHardStops applies hard stop rules during backtest
func (br *BacktestRunner) enforceHardStops(ctx *Context, t time.Time) {
	rc := br.config.StrategyConfig.RiskControl
	for _, pos := range ctx.Positions {
		if pos.Quantity == 0 {
			continue
		}

		pnlPct := 0.0
		if pos.MarginUsed > 0 {
			pnlPct = pos.UnrealizedPnL / pos.MarginUsed
		}

		reason := ""
		if rc.HardStopLossPct > 0 && pnlPct <= -rc.HardStopLossPct {
			reason = "hard_stop"
		}

		if reason != "" {
			var res map[string]interface{}
			var err error
			if pos.Side == "long" {
				res, err = br.simTrader.CloseLong(pos.Symbol, 0)
			} else {
				res, err = br.simTrader.CloseShort(pos.Symbol, 0)
			}
			if err == nil {
				pnl := res["realizedPnl"].(float64)
				br.recordTrade(t, pos.Symbol, "close_"+pos.Side, pos.Side, res["price"].(float64), res["qty"].(float64), 0, pnl, 0, reason)
			}
		}
	}
}

// closeAllPositions closes all open positions at end of backtest
func (br *BacktestRunner) closeAllPositions(reason string) {
	positions, _ := br.simTrader.GetPositions()
	for _, pos := range positions {
		symbol := pos["symbol"].(string)
		side := pos["side"].(string)
		var res map[string]interface{}
		var err error
		if side == "long" {
			res, err = br.simTrader.CloseLong(symbol, 0)
		} else {
			res, err = br.simTrader.CloseShort(symbol, 0)
		}
		if err == nil {
			pnl := res["realizedPnl"].(float64)
			br.recordTrade(br.result.EndTime, symbol, "close_"+side, side, res["price"].(float64), res["qty"].(float64), 0, pnl, 0, reason)
		}
	}
}

// recordTrade logs a trade to the result
func (br *BacktestRunner) recordTrade(t time.Time, symbol, action, side string, price, qty float64, leverage int, pnl, fee float64, reason string) {
	br.result.mu.Lock()
	defer br.result.mu.Unlock()

	br.result.tradeCounter++
	br.result.FinalBalance += pnl - fee
	_, equity, _, _ := br.simTrader.GetTradeStats()
	br.result.FinalEquity = equity

	trade := BacktestTrade{
		ID:        br.result.tradeCounter,
		Timestamp: t,
		Symbol:    symbol,
		Action:    action,
		Side:      side,
		Price:     price,
		Quantity:  qty,
		Leverage:  leverage,
		PnL:       pnl,
		Fee:       fee,
		Equity:    equity,
		Reason:    reason,
	}
	br.result.Trades = append(br.result.Trades, trade)

	if pnl > 0 {
		br.result.WinningTrades++
	} else if pnl < 0 {
		br.result.LosingTrades++
	}

	logJSON, _ := json.Marshal(trade)
	br.result.TradeLogJSON = append(br.result.TradeLogJSON, string(logJSON))

	// Track max drawdown
	if equity > br.result.peakEquity {
		br.result.peakEquity = equity
	}
	dd := (br.result.peakEquity - equity) / br.result.peakEquity
	if dd > br.result.MaxDrawdownPct {
		br.result.MaxDrawdownPct = dd
	}
}

// finalize computes final statistics
func (br *BacktestRunner) finalize() {
	br.result.TotalTrades = br.result.WinningTrades + br.result.LosingTrades
	if br.result.TotalTrades > 0 {
		br.result.WinRate = float64(br.result.WinningTrades) / float64(br.result.TotalTrades)
	}
	if br.result.InitialBalance > 0 {
		br.result.TotalReturnPct = (br.result.FinalEquity - br.result.InitialBalance) / br.result.InitialBalance
	}
}

// buildTimeline creates a sorted list of all unique candle close timestamps
func (br *BacktestRunner) buildTimeline() []int64 {
	tsSet := make(map[int64]bool)
	for _, kls := range br.klines {
		for _, k := range kls {
			tsSet[k.CloseTime] = true
		}
	}
	timeline := make([]int64, 0, len(tsSet))
	for ts := range tsSet {
		timeline = append(timeline, ts)
	}
	sort.Slice(timeline, func(i, j int) bool { return timeline[i] < timeline[j] })
	return timeline
}

// getPriceAt returns the close price for a symbol at or before time t
func (br *BacktestRunner) getPriceAt(symbol string, t time.Time) float64 {
	kls, ok := br.klines[symbol]
	if !ok {
		return 0
	}
	cutoff := t.UnixMilli()
	var price float64
	for _, k := range kls {
		if k.CloseTime <= cutoff {
			price = k.Close
		} else {
			break
		}
	}
	return price
}

// priceOracle is used by SimTrader to get current prices
func (br *BacktestRunner) priceOracle(symbol string) (float64, error) {
	if price, ok := br.priceCache[symbol]; ok && price > 0 {
		return price, nil
	}
	return 0, fmt.Errorf("no price available for %s", symbol)
}

// calculateEMA computes a simple EMA
func calculateEMA(klines []market.Kline, period int) float64 {
	if len(klines) < period {
		return 0
	}
	multiplier := 2.0 / float64(period+1)
	ema := klines[0].Close
	for i := 1; i < len(klines); i++ {
		ema = (klines[i].Close-ema)*multiplier + ema
	}
	return ema
}

// calculateRSI computes a simple RSI
func calculateRSI(klines []market.Kline, period int) float64 {
	if len(klines) < period+1 {
		return 50
	}
	var gains, losses float64
	for i := len(klines) - period; i < len(klines); i++ {
		change := klines[i].Close - klines[i-1].Close
		if change > 0 {
			gains += change
		} else {
			losses += -change
		}
	}
	if losses == 0 {
		return 100
	}
	rs := gains / losses
	return 100 - (100 / (1 + rs))
}
