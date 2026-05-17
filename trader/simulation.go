package trader

import (
	"fmt"
	"nofx/backtest"
	"nofx/logger"
	"nofx/market"
	"nofx/trader/types"
	"time"
)

// NewSimulationExchange creates a SimTrader for paper trading.
// Uses Binance REST API to fetch real-time prices for P&L calculation.
// The returned types.Trader implements the full interface, so it can
// be swapped directly into AutoTrader as the exchange adapter.
func NewSimulationExchange(initialBalance float64) types.Trader {
	apiClient := market.NewAPIClient()

	priceOracle := func(symbol string) (float64, error) {
		price, err := apiClient.GetCurrentPrice(symbol)
		if err != nil {
			return 0, fmt.Errorf("simulation price fetch failed for %s: %w", symbol, err)
		}
		return price, nil
	}

	sim := backtest.NewSimTrader(initialBalance, priceOracle)
	sim.SetFeeRate(0.0006)

	logger.Infof("🔄 Simulation exchange created with initial balance: %.2f USDT", initialBalance)
	return sim
}

// IsSimulationExchange checks if a types.Trader is a SimTrader (paper trading)
func IsSimulationExchange(t types.Trader) bool {
	_, ok := t.(*backtest.SimTrader)
	return ok
}

// simulationPriceSync runs every 30s to update SimTrader position prices
// using real-time Binance market data, so P&L is current.
// Runs as a goroutine started in AutoTrader.Run().
func (at *AutoTrader) simulationPriceSync() {
	defer at.monitorWg.Done()

	ticker := time.NewTicker(15 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-ticker.C:
			at.updateSimulationPrices()
		case <-at.stopMonitorCh:
			return
		}
	}
}

// updateSimulationPrices refreshes mark prices for all simulation positions
func (at *AutoTrader) updateSimulationPrices() {
	sim, ok := at.trader.(*backtest.SimTrader)
	if !ok {
		return
	}

	sim.UpdatePrices()

	// Log current equity periodically
	equity := sim.GetEquity()
	pnl := equity - at.initialBalance
	pnlPct := 0.0
	if at.initialBalance > 0 {
		pnlPct = (pnl / at.initialBalance) * 100
	}

	posCount := 0
	_, _, _, posCount = sim.GetTradeStats()

	at.logInfof("📊 Simulation P&L: %.2f USDT (%.2f%%), Equity: %.2f, Positions: %d",
		pnl, pnlPct, equity, posCount)

	// Sync live equity back to SimulationBalance so the SIMULATION exchange
	// account card reflects real-time P&L. This is safe because InitialBalance
	// is only set from SimulationBalance when InitialBalance <= 0 (i.e., first
	// creation), and handleUpdateTrader guards against overwriting it on edits.
	if at.store != nil && at.exchangeID != "" {
		if err := at.store.Exchange().UpdateSimulationBalance(at.userID, at.exchangeID, equity); err != nil {
			at.logWarnf("⚠️ Failed to sync SimulationBalance: %v", err)
		}
	}
}
