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
	"time"
)

// CycleReplayConfig configures a cycle replay backtest run
type CycleReplayConfig struct {
	TraderID          string               `json:"trader_id"`
	FromCycle         int                  `json:"from_cycle"`
	ToCycle           int                  `json:"to_cycle"`
	InitialBalance    float64              `json:"initial_balance"`
	StrategyConfig    store.StrategyConfig `json:"strategy_config"`
	Model             string               `json:"model"`
}

// ReplayComparisonResult compares original vs replayed decisions for one cycle
type ReplayComparisonResult struct {
	CycleNumber  int        `json:"cycle_number"`
	Timestamp    time.Time  `json:"timestamp"`
	OriginalAction string   `json:"original_action"`
	NewAction    string     `json:"new_action"`
	Match        bool       `json:"match"` // Did the AI make the same call?
	Price        float64    `json:"price"`
	Reasoning    string     `json:"reasoning,omitempty"`
}

// CycleReplayResult holds the full replay output
type CycleReplayResult struct {
	Config       CycleReplayConfig        `json:"config"`
	TotalCycles  int                      `json:"total_cycles"`
	MatchCount   int                      `json:"match_count"`
	MatchRate    float64                  `json:"match_rate"`
	Comparisons  []ReplayComparisonResult `json:"comparisons"`
}

// CycleReplayRunner replays saved cycles with current code/prompt
type CycleReplayRunner struct {
	config    CycleReplayConfig
	strategy  *StrategyEngine
	mcpClient mcp.AIClient
	store     *store.Store
	sim       *backtest.SimTrader
	result    *CycleReplayResult
	lastPrice map[string]float64 // symbol -> last known price for P&L
}

// NewCycleReplayRunner creates a new replay runner
func NewCycleReplayRunner(config CycleReplayConfig, mcpClient mcp.AIClient, st *store.Store) *CycleReplayRunner {
	if config.Model == "" {
		config.Model = "deepseek"
	}
	return &CycleReplayRunner{
		config:    config,
		strategy:  NewStrategyEngine(&config.StrategyConfig),
		mcpClient: mcpClient,
		store:     st,
		result: &CycleReplayResult{
			Config:      config,
			Comparisons: make([]ReplayComparisonResult, 0),
		},
		lastPrice: make(map[string]float64),
	}
}

// Run executes the cycle replay
func (rr *CycleReplayRunner) Run() (*CycleReplayResult, error) {
	// 1. Fetch saved cycle snapshots from DB
	records, err := rr.store.Decision().GetCyclesInRange(rr.config.TraderID, rr.config.FromCycle, rr.config.ToCycle)
	if err != nil {
		return nil, fmt.Errorf("failed to fetch cycles: %w", err)
	}
	if len(records) == 0 {
		return nil, fmt.Errorf("no cycle snapshots found in range %d-%d", rr.config.FromCycle, rr.config.ToCycle)
	}

	logger.Infof("🔄 CycleReplay: loaded %d cycles (%d-%d)", len(records), rr.config.FromCycle, rr.config.ToCycle)

	// 2. Initialize sim trader
	rr.sim = backtest.NewSimTrader(rr.config.InitialBalance, rr.priceOracle)
	rr.sim.SetFeeRate(0.0006)
	rr.result.TotalCycles = len(records)

	// 3. Parse original decisions for comparison
	var originalDecisions []store.DecisionAction
	if err := json.Unmarshal([]byte(records[0].Decisions), &originalDecisions); err != nil {
		// Not critical, comparison will show empty
	}

	// 4. Replay each cycle
	for i, dbRec := range records {
		// Parse the snapshot
		var snap CycleSnapshot
		if err := json.Unmarshal([]byte(dbRec.MarketDataJSON), &snap); err != nil {
			logger.Warnf("⚠️ CycleReplay: failed to parse snapshot for cycle %d: %v", dbRec.CycleNumber, err)
			continue
		}

		// Parse original decisions for this cycle
		var origDecisions []store.DecisionAction
		json.Unmarshal([]byte(dbRec.Decisions), &origDecisions)

		// Build trading context from snapshot
		ctx := rr.buildContextFromSnapshot(&snap, i)

		// Apply current strategy engine (new prompt template, new veto rules)
		decision, err := GetFullDecisionWithStrategy(ctx, rr.mcpClient, rr.strategy, "balanced")
		newAction := ""
		newReasoning := ""
		if err == nil && len(decision.Decisions) > 0 {
			newAction = decision.Decisions[0].Action
			newReasoning = decision.Decisions[0].Reasoning
		} else if err != nil {
			newAction = "error"
			newReasoning = err.Error()
		}

		// Get original action for comparison
		origAction := ""
		if len(origDecisions) > 0 {
			origAction = origDecisions[0].Action
		}

		// Execute new decisions on sim trader for P&L tracking
		if err == nil {
			for _, d := range decision.Decisions {
				rr.executeSimDecision(d, &snap)
			}
		}

		// Record comparison
		match := origAction != "" && origAction == newAction
		if match {
			rr.result.MatchCount++
		}

		price := 0.0
		for _, p := range snap.Prices {
			price = p
			break
		}

		rr.result.Comparisons = append(rr.result.Comparisons, ReplayComparisonResult{
			CycleNumber:    snap.CycleNumber,
			Timestamp:      snap.Timestamp,
			OriginalAction: origAction,
			NewAction:      newAction,
			Match:          match,
			Price:          price,
			Reasoning:      newReasoning,
		})

		// Update last prices for P&L
		for sym, p := range snap.Prices {
			rr.lastPrice[sym] = p
		}
	}

	// Finalize stats
	if rr.result.TotalCycles > 0 {
		rr.result.MatchRate = float64(rr.result.MatchCount) / float64(rr.result.TotalCycles)
	}

	return rr.result, nil
}

// buildContextFromSnapshot reconstructs a Context from a saved CycleSnapshot
func (rr *CycleReplayRunner) buildContextFromSnapshot(snap *CycleSnapshot, _ int) *Context {
	ctx := &Context{
		CurrentTime:    snap.Timestamp.Format("2006-01-02 15:04:05 UTC"),
		CallCount:      snap.CycleNumber,
		MarketDataMap:  make(map[string]*market.Data),
		CandidateCoins: make([]CandidateCoin, 0),
		Account: AccountInfo{
			TotalEquity:      snap.Account.TotalEquity,
			AvailableBalance: snap.Account.AvailableBalance,
		},
	}

	// Rebuild MarketDataMap from snapshot
	for sym, price := range snap.Prices {
		ctx.CandidateCoins = append(ctx.CandidateCoins, CandidateCoin{Symbol: sym, Sources: []string{"replay"}})

		md := &market.Data{
			Symbol:       sym,
			CurrentPrice: price,
			TimeframeData: make(map[string]*market.TimeframeSeriesData),
		}

		// 1h timeframe
		if macd, ok := snap.TimeframeMACD[sym]["1h"]; ok {
			md.TimeframeData["1h"] = &market.TimeframeSeriesData{
				MACDValues: []float64{macd},
			}
		}
		if ema, ok := snap.TimeframeEMA[sym]["1h"]; ok {
			if md.TimeframeData["1h"] == nil {
				md.TimeframeData["1h"] = &market.TimeframeSeriesData{}
			}
			md.TimeframeData["1h"].EMA20Values = []float64{ema}
		}
		if rsi, ok := snap.TimeframeRSI[sym]["1h"]; ok {
			if md.TimeframeData["1h"] == nil {
				md.TimeframeData["1h"] = &market.TimeframeSeriesData{}
			}
			md.TimeframeData["1h"].RSI7Values = []float64{rsi}
		}

		// 15m timeframe
		if macd, ok := snap.TimeframeMACD[sym]["15m"]; ok {
			md.TimeframeData["15m"] = &market.TimeframeSeriesData{
				MACDValues: []float64{macd},
			}
		}
		if ema, ok := snap.TimeframeEMA[sym]["15m"]; ok {
			if md.TimeframeData["15m"] == nil {
				md.TimeframeData["15m"] = &market.TimeframeSeriesData{}
			}
			md.TimeframeData["15m"].EMA20Values = []float64{ema}
		}
		if rsi, ok := snap.TimeframeRSI[sym]["15m"]; ok {
			if md.TimeframeData["15m"] == nil {
				md.TimeframeData["15m"] = &market.TimeframeSeriesData{}
			}
			md.TimeframeData["15m"].RSI7Values = []float64{rsi}
		}
		if bb, ok := snap.TimeframeBB[sym]["15m"]; ok {
			// Add synthetic klines for Bollinger width
			if md.TimeframeData["15m"] == nil {
				md.TimeframeData["15m"] = &market.TimeframeSeriesData{}
			}
			// Add 20 klines with close=price to make BB width calculation work
			klines := make([]market.KlineBar, 20)
			for i := range klines {
				klines[i].Close = price
			}
			md.TimeframeData["15m"].Klines = klines
			_ = bb // BB info is used by prompt builder context, not directly in data
		}

		// 1m timeframe
		if macd, ok := snap.TimeframeMACD[sym]["1m"]; ok {
			md.TimeframeData["1m"] = &market.TimeframeSeriesData{
				MACDValues: []float64{macd},
			}
		}
		if ema, ok := snap.TimeframeEMA[sym]["1m"]; ok {
			if md.TimeframeData["1m"] == nil {
				md.TimeframeData["1m"] = &market.TimeframeSeriesData{}
			}
			md.TimeframeData["1m"].EMA20Values = []float64{ema}
		}
		if rsi, ok := snap.TimeframeRSI[sym]["1m"]; ok {
			if md.TimeframeData["1m"] == nil {
				md.TimeframeData["1m"] = &market.TimeframeSeriesData{}
			}
			md.TimeframeData["1m"].RSI7Values = []float64{rsi}
		}

		// Set CurrentRSI7 from 15m for backward compat
		if rsi, ok := snap.TimeframeRSI[sym]["15m"]; ok {
			md.CurrentRSI7 = rsi
		}
		if ema, ok := snap.TimeframeEMA[sym]["1h"]; ok {
			md.CurrentEMA20 = ema
		}

		ctx.MarketDataMap[sym] = md
	}

	// Sort candidate coins for deterministic output
	sort.Slice(ctx.CandidateCoins, func(i, j int) bool {
		return ctx.CandidateCoins[i].Symbol < ctx.CandidateCoins[j].Symbol
	})

	// Rebuild positions
	for _, p := range snap.Positions {
		currentPrice := snap.Prices[p.Symbol]
		unrealizedPnL := 0.0
		if p.Quantity > 0 && p.EntryPrice > 0 {
			if p.Side == "long" {
				unrealizedPnL = (currentPrice - p.EntryPrice) * p.Quantity
			} else {
				unrealizedPnL = (p.EntryPrice - currentPrice) * p.Quantity
			}
		}

		leverage := p.Leverage
		if leverage <= 0 {
			leverage = 1
		}
		marginUsed := (p.Quantity * currentPrice) / float64(leverage)
		pnlPct := 0.0
		if marginUsed > 0 {
			pnlPct = (unrealizedPnL / marginUsed) * 100
		}

		ctx.Positions = append(ctx.Positions, PositionInfo{
			Symbol:           p.Symbol,
			Side:             p.Side,
			EntryPrice:       p.EntryPrice,
			MarkPrice:        currentPrice,
			Quantity:         p.Quantity,
			Leverage:         leverage,
			UnrealizedPnL:    unrealizedPnL,
			UnrealizedPnLPct: pnlPct,
			MarginUsed:       marginUsed,
		})
	}

	// Set leverage defaults
	ctx.BTCETHLeverage = 3
	ctx.AltcoinLeverage = 2

	return ctx
}

// executeSimDecision simulates a trade on the SimTrader
func (rr *CycleReplayRunner) executeSimDecision(d Decision, snap *CycleSnapshot) {
	price := snap.Prices[d.Symbol]
	if price <= 0 {
		return
	}

	switch d.Action {
	case "open_long":
		price, _ := rr.sim.GetPrice(d.Symbol)
		qty := d.PositionSizeUSD / price
		rr.sim.OpenLong(d.Symbol, qty, d.Leverage)
	case "open_short":
		price, _ := rr.sim.GetPrice(d.Symbol)
		qty := d.PositionSizeUSD / price
		rr.sim.OpenShort(d.Symbol, qty, d.Leverage)
	case "close_long":
		rr.sim.CloseLong(d.Symbol, 0)
	case "close_short":
		rr.sim.CloseShort(d.Symbol, 0)
	}
}

// priceOracle provides current prices to SimTrader
func (rr *CycleReplayRunner) priceOracle(symbol string) (float64, error) {
	if price, ok := rr.lastPrice[symbol]; ok && price > 0 {
		return price, nil
	}
	return 0, fmt.Errorf("no price available for %s", symbol)
}
