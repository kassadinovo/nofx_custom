package kernel

import (
	"time"
	"nofx/market"
)

// BuildCycleSnapshot extracts a CycleSnapshot from a live trading Context.
func BuildCycleSnapshot(ctx *Context) (*CycleSnapshot, error) {
	snap := &CycleSnapshot{
		CycleNumber:  ctx.CallCount,
		Timestamp:    time.Now().UTC(),
		Prices:       make(map[string]float64),
		TimeframeMACD: make(map[string]map[string]float64),
		TimeframeEMA:  make(map[string]map[string]float64),
		TimeframeRSI:  make(map[string]map[string]float64),
		TimeframeBB:   make(map[string]map[string]float64),
	}

	for sym, md := range ctx.MarketDataMap {
		if md == nil {
			continue
		}
		snap.Prices[sym] = md.CurrentPrice

		for tf, td := range md.TimeframeData {
			if td == nil {
				continue
			}
			// MACD
			if len(td.MACDValues) > 0 {
				if snap.TimeframeMACD[sym] == nil {
					snap.TimeframeMACD[sym] = make(map[string]float64)
				}
				snap.TimeframeMACD[sym][tf] = td.MACDValues[len(td.MACDValues)-1]
			}
			// EMA20
			if len(td.EMA20Values) > 0 {
				if snap.TimeframeEMA[sym] == nil {
					snap.TimeframeEMA[sym] = make(map[string]float64)
				}
				snap.TimeframeEMA[sym][tf] = td.EMA20Values[len(td.EMA20Values)-1]
			}
			// RSI7
			if len(td.RSI7Values) > 0 {
				if snap.TimeframeRSI[sym] == nil {
					snap.TimeframeRSI[sym] = make(map[string]float64)
				}
				snap.TimeframeRSI[sym][tf] = td.RSI7Values[len(td.RSI7Values)-1]
			}
		}

		// Bollinger Band width from 15m
		if td, ok := md.TimeframeData["15m"]; ok && td != nil && len(td.Klines) >= 20 {
			bw := calcBBWidth(td.Klines)
			if snap.TimeframeBB[sym] == nil {
				snap.TimeframeBB[sym] = make(map[string]float64)
			}
			snap.TimeframeBB[sym]["15m"] = bw
		}
	}

	// Positions
	for _, p := range ctx.Positions {
		snap.Positions = append(snap.Positions, CyclePosition{
			Symbol:     p.Symbol,
			Side:       p.Side,
			EntryPrice: p.EntryPrice,
			Quantity:   p.Quantity,
			Leverage:   p.Leverage,
		})
	}

	// Account
	snap.Account = CycleAccount{
		TotalEquity:      ctx.Account.TotalEquity,
		AvailableBalance: ctx.Account.AvailableBalance,
	}

	return snap, nil
}

// calcBBWidth computes (upper - lower) / middle * 100 for Bollinger Bands
func calcBBWidth(klines []market.KlineBar) float64 {
	n := len(klines)
	if n < 20 {
		return 0
	}
	sum := 0.0
	for i := n - 20; i < n; i++ {
		sum += klines[i].Close
	}
	sma := sum / 20.0
	if sma <= 0 {
		return 0
	}
	variance := 0.0
	for i := n - 20; i < n; i++ {
		diff := klines[i].Close - sma
		variance += diff * diff
	}
	stdDev := 0.0
	if variance > 0 {
		stdDev = sqrt(variance / 20.0)
	}
	return (4.0 * stdDev) / sma * 100
}

// sqrt is a simple sqrt helper to avoid importing math
func sqrt(x float64) float64 {
	if x <= 0 {
		return 0
	}
	z := x / 2.0
	for i := 0; i < 10; i++ {
		z -= (z*z - x) / (2 * z)
	}
	return z
}

// CycleSnapshot captures all data needed to replay a single trading cycle.
// Stored per cycle in DecisionRecord — used by the cycle replay backtest engine
// to re-run decisions with updated code/prompt against the same market context.
type CycleSnapshot struct {
	CycleNumber  int                            `json:"cycle_number"`
	Timestamp    time.Time                      `json:"timestamp"`
	Prices       map[string]float64             `json:"prices"`        // symbol -> current price
	TimeframeMACD map[string]map[string]float64 `json:"tf_macd"`      // symbol -> timeframe -> macd
	TimeframeEMA  map[string]map[string]float64 `json:"tf_ema"`       // symbol -> timeframe -> ema20
	TimeframeRSI  map[string]map[string]float64 `json:"tf_rsi"`       // symbol -> timeframe -> rsi7
	TimeframeBB   map[string]map[string]float64 `json:"tf_bb"`        // symbol -> timeframe -> bb_width%
	Positions     []CyclePosition               `json:"positions"`
	Account       CycleAccount                  `json:"account"`
}

// CyclePosition compact position snapshot for replay
type CyclePosition struct {
	Symbol     string  `json:"symbol"`
	Side       string  `json:"side"`
	EntryPrice float64 `json:"entry_price"`
	Quantity   float64 `json:"quantity"`
	Leverage   int     `json:"leverage"`
}

// CycleAccount compact account snapshot for replay
type CycleAccount struct {
	TotalEquity      float64 `json:"total_equity"`
	AvailableBalance float64 `json:"available_balance"`
}
