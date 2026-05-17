package backtest

import (
	"fmt"
	"math"
	"nofx/trader/types"
	"strings"
	"sync"
	"time"
)

// SimPosition represents a simulated open position
type SimPosition struct {
	Symbol        string
	Side          string // "long" or "short"
	EntryPrice    float64
	MarkPrice     float64
	Quantity      float64
	Leverage      int
	UnrealizedPnL float64
	EntryTime     time.Time
	StopLossPrice  float64 // Trigger price for stop-loss (0 = not set)
	TakeProfitPrice float64 // Trigger price for take-profit (0 = not set)
}

// SimTrader is a simulated trader for backtesting.
// It implements the core Trader interface methods needed for backtesting.
type SimTrader struct {
	mu sync.RWMutex

	balance     float64 // total equity
	available   float64 // available balance
	positions   map[string]*SimPosition // key: symbol_side
	feeRate     float64 // taker fee rate (default 0.0006 = 0.06%)
	priceOracle func(symbol string) (float64, error)
}

// NewSimTrader creates a new simulated trader with initial balance
func NewSimTrader(initialBalance float64, priceOracle func(symbol string) (float64, error)) *SimTrader {
	return &SimTrader{
		balance:     initialBalance,
		available:   initialBalance,
		positions:   make(map[string]*SimPosition),
		feeRate:     0.0006, // Binance futures taker fee
		priceOracle: priceOracle,
	}
}

// SetFeeRate sets the trading fee rate (default 0.0006)
func (s *SimTrader) SetFeeRate(rate float64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.feeRate = rate
}

// GetBalance returns simulated account balance
func (s *SimTrader) GetBalance() (map[string]interface{}, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	unrealized := s.totalUnrealizedPnL()
	return map[string]interface{}{
		"totalWalletBalance":  s.balance,
		"totalEquity":         s.balance + unrealized,
		"availableBalance":    s.available,
		"totalUnrealizedProfit": unrealized,
	}, nil
}

// GetPositions returns all simulated open positions in exchange-compatible format
func (s *SimTrader) GetPositions() ([]map[string]interface{}, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	result := make([]map[string]interface{}, 0, len(s.positions))
	for _, pos := range s.positions {
		qty := pos.Quantity
		if pos.Side == "short" {
			qty = -qty
		}
		result = append(result, map[string]interface{}{
			"symbol":           pos.Symbol,
			"side":             pos.Side,
			"entryPrice":       pos.EntryPrice,
			"markPrice":        pos.MarkPrice,
			"positionAmt":      qty,
			"unRealizedProfit": pos.UnrealizedPnL,
			"liquidationPrice": 0.0,
			"leverage":         float64(pos.Leverage),
		})
	}
	return result, nil
}

// GetPrice returns the current price for a symbol via the price oracle.
func (s *SimTrader) GetPrice(symbol string) (float64, error) {
	return s.priceOracle(symbol)
}

// OpenLong simulates opening a long position.
// quantity is in base asset units (e.g., DOGE, BTC), matching the types.Trader interface.
func (s *SimTrader) OpenLong(symbol string, quantity float64, leverage int) (map[string]interface{}, error) {
	return s.openPosition(symbol, "long", quantity, leverage)
}

// OpenShort simulates opening a short position.
// quantity is in base asset units (e.g., DOGE, BTC), matching the types.Trader interface.
func (s *SimTrader) OpenShort(symbol string, quantity float64, leverage int) (map[string]interface{}, error) {
	return s.openPosition(symbol, "short", quantity, leverage)
}

// openPosition is the internal open logic for both long and short.
// quantity is in base asset units; notional value (USD) is computed internally.
func (s *SimTrader) openPosition(symbol string, side string, quantity float64, leverage int) (map[string]interface{}, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	price, err := s.priceOracle(symbol)
	if err != nil {
		return nil, fmt.Errorf("failed to get price for %s: %w", symbol, err)
	}

	key := symbol + "_" + side
	if _, exists := s.positions[key]; exists {
		return nil, fmt.Errorf("position already exists for %s %s", symbol, side)
	}

	notionalValue := quantity * price
	margin := notionalValue / float64(leverage)
	fee := notionalValue * s.feeRate

	if s.available < margin+fee {
		return nil, fmt.Errorf("insufficient balance: need %.2f, have %.2f", margin+fee, s.available)
	}

	s.available -= margin + fee

	s.positions[key] = &SimPosition{
		Symbol:     symbol,
		Side:       side,
		EntryPrice: price,
		MarkPrice:  price,
		Quantity:   quantity,
		Leverage:   leverage,
		EntryTime:  time.Now(),
	}

	return map[string]interface{}{
		"orderId": fmt.Sprintf("sim_open_%s_%s_%d", symbol, side, time.Now().Unix()),
		"status":  "FILLED",
		"price":   price,
		"qty":     quantity,
		"fee":     fee,
	}, nil
}

// CloseLong simulates closing a long position
func (s *SimTrader) CloseLong(symbol string, quantity float64) (map[string]interface{}, error) {
	return s.closePosition(symbol, "long", quantity)
}

// CloseShort simulates closing a short position
func (s *SimTrader) CloseShort(symbol string, quantity float64) (map[string]interface{}, error) {
	return s.closePosition(symbol, "short", quantity)
}

// closePosition is the internal close logic
func (s *SimTrader) closePosition(symbol string, side string, quantity float64) (map[string]interface{}, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	key := symbol + "_" + side
	pos, exists := s.positions[key]
	if !exists {
		return nil, fmt.Errorf("no open %s position for %s", side, symbol)
	}

	price, err := s.priceOracle(symbol)
	if err != nil {
		return nil, fmt.Errorf("failed to get price for %s: %w", symbol, err)
	}

	closeQty := pos.Quantity
	if quantity > 0 {
		closeQty = math.Min(quantity, pos.Quantity)
	}

	notional := closeQty * price
	fee := notional * s.feeRate

	// Calculate PnL
	var pnl float64
	if side == "long" {
		pnl = (price - pos.EntryPrice) * closeQty
	} else {
		pnl = (pos.EntryPrice - price) * closeQty
	}

	marginReleased := (pos.EntryPrice * closeQty) / float64(pos.Leverage)
	s.available += marginReleased + pnl - fee
	s.balance += pnl - fee

	if closeQty >= pos.Quantity-1e-9 {
		delete(s.positions, key)
	} else {
		pos.Quantity -= closeQty
	}

	return map[string]interface{}{
		"orderId":    fmt.Sprintf("sim_close_%s_%s_%d", symbol, side, time.Now().Unix()),
		"status":     "FILLED",
		"price":      price,
		"qty":        closeQty,
		"fee":        fee,
		"realizedPnl": pnl - fee,
	}, nil
}

// GetMarketPrice returns the current market price from the oracle
func (s *SimTrader) GetMarketPrice(symbol string) (float64, error) {
	return s.priceOracle(symbol)
}

// SetLeverage is a no-op for simulation
func (s *SimTrader) SetLeverage(symbol string, leverage int) error {
	return nil
}

// SetMarginMode is a no-op for simulation
func (s *SimTrader) SetMarginMode(symbol string, isCrossMargin bool) error {
	return nil
}

// SetStopLoss stores the stop-loss trigger price for a simulated position
func (s *SimTrader) SetStopLoss(symbol string, positionSide string, quantity, stopPrice float64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	key := symbol + "_" + strings.ToLower(positionSide)
	if pos, ok := s.positions[key]; ok {
		pos.StopLossPrice = stopPrice
	}
	return nil
}

// SetTakeProfit stores the take-profit trigger price for a simulated position
func (s *SimTrader) SetTakeProfit(symbol string, positionSide string, quantity, takeProfitPrice float64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	key := symbol + "_" + strings.ToLower(positionSide)
	if pos, ok := s.positions[key]; ok {
		pos.TakeProfitPrice = takeProfitPrice
	}
	return nil
}

// GetStopLossPrice returns the stored stop-loss price for a position (0 if not set)
func (s *SimTrader) GetStopLossPrice(symbol, side string) float64 {
	s.mu.RLock()
	defer s.mu.RUnlock()
	key := symbol + "_" + side
	if pos, ok := s.positions[key]; ok {
		return pos.StopLossPrice
	}
	return 0
}

// GetTakeProfitPrice returns the stored take-profit price for a position (0 if not set)
func (s *SimTrader) GetTakeProfitPrice(symbol, side string) float64 {
	s.mu.RLock()
	defer s.mu.RUnlock()
	key := symbol + "_" + side
	if pos, ok := s.positions[key]; ok {
		return pos.TakeProfitPrice
	}
	return 0
}

// ClearSLTP clears stop-loss and take-profit prices for a position (called after close)
func (s *SimTrader) ClearSLTP(symbol, side string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	key := symbol + "_" + side
	if pos, ok := s.positions[key]; ok {
		pos.StopLossPrice = 0
		pos.TakeProfitPrice = 0
	}
}

// CancelStopLossOrders is a no-op
func (s *SimTrader) CancelStopLossOrders(symbol string) error { return nil }

// CancelTakeProfitOrders is a no-op
func (s *SimTrader) CancelTakeProfitOrders(symbol string) error { return nil }

// CancelAllOrders is a no-op
func (s *SimTrader) CancelAllOrders(symbol string) error { return nil }

// CancelStopOrders is a no-op
func (s *SimTrader) CancelStopOrders(symbol string) error { return nil }

// FormatQuantity formats quantity (no-op for simulation)
func (s *SimTrader) FormatQuantity(symbol string, quantity float64) (string, error) {
	return fmt.Sprintf("%.4f", quantity), nil
}

// GetOrderStatus returns a simulated filled order
func (s *SimTrader) GetOrderStatus(symbol string, orderID string) (map[string]interface{}, error) {
	return map[string]interface{}{
		"status":      "FILLED",
		"avgPrice":    0,
		"executedQty": 0,
		"commission":  0,
	}, nil
}

// GetClosedPnL returns empty (simulation tracks its own history)
func (s *SimTrader) GetClosedPnL(startTime time.Time, limit int) ([]types.ClosedPnLRecord, error) {
	return nil, nil
}

// GetOpenOrders returns empty
func (s *SimTrader) GetOpenOrders(symbol string) ([]types.OpenOrder, error) {
	return nil, nil
}

// UpdatePrices updates mark prices for all positions (called by backtest engine each tick)
func (s *SimTrader) UpdatePrices() {
	s.mu.Lock()
	defer s.mu.Unlock()

	for _, pos := range s.positions {
		price, err := s.priceOracle(pos.Symbol)
		if err != nil {
			continue
		}
		pos.MarkPrice = price
		if pos.Side == "long" {
			pos.UnrealizedPnL = (price - pos.EntryPrice) * pos.Quantity
		} else {
			pos.UnrealizedPnL = (pos.EntryPrice - price) * pos.Quantity
		}
	}
}

// GetEquity returns current total equity (balance + unrealized PnL)
func (s *SimTrader) GetEquity() float64 {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.balance + s.totalUnrealizedPnL()
}

// GetTradeStats returns basic statistics
func (s *SimTrader) GetTradeStats() (balance, equity, unrealized float64, posCount int) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	unrealized = s.totalUnrealizedPnL()
	return s.balance, s.balance + unrealized, unrealized, len(s.positions)
}

func (s *SimTrader) totalUnrealizedPnL() float64 {
	var total float64
	for _, pos := range s.positions {
		total += pos.UnrealizedPnL
	}
	return total
}

// SimTrader implements the Trader interface
var _ types.Trader = (*SimTrader)(nil)
