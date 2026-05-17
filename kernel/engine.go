package kernel

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"math/rand"
	"net/http"
	"nofx/logger"
	"nofx/market"
	"nofx/provider/hyperliquid"
	"nofx/provider/nofxos"
	"nofx/security"
	"nofx/store"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// ============================================================================
// Type Definitions
// ============================================================================

// PositionInfo position information
type PositionInfo struct {
	Symbol           string  `json:"symbol"`
	Side             string  `json:"side"` // "long" or "short"
	EntryPrice       float64 `json:"entry_price"`
	MarkPrice        float64 `json:"mark_price"`
	Quantity         float64 `json:"quantity"`
	Leverage         int     `json:"leverage"`
	UnrealizedPnL    float64 `json:"unrealized_pnl"`
	UnrealizedPnLPct float64 `json:"unrealized_pnl_pct"`
	PeakPnLPct       float64 `json:"peak_pnl_pct"` // Historical peak profit percentage
	LiquidationPrice float64 `json:"liquidation_price"`
	MarginUsed       float64 `json:"margin_used"`
	UpdateTime       int64   `json:"update_time"` // Position update timestamp (milliseconds)

	// Stop-loss / take-profit (from exchange orders or calculated)
	StopLoss   float64 `json:"stop_loss"`
	TakeProfit float64 `json:"take_profit"`

	// Entry signal snapshot (recorded at open time)
	EntryMACD    float64 `json:"entry_macd"`
	EntryEMA20   float64 `json:"entry_ema20"`
	EntryRSI     float64 `json:"entry_rsi"`
	EntryATR14   float64 `json:"entry_atr14"`
}

// AccountInfo account information
type AccountInfo struct {
	TotalEquity      float64 `json:"total_equity"`      // Account equity
	AvailableBalance float64 `json:"available_balance"` // Available balance
	UnrealizedPnL    float64 `json:"unrealized_pnl"`    // Unrealized profit/loss
	TotalPnL         float64 `json:"total_pnl"`         // Total profit/loss
	TotalPnLPct      float64 `json:"total_pnl_pct"`     // Total profit/loss percentage
	MarginUsed       float64 `json:"margin_used"`       // Used margin
	MarginUsedPct    float64 `json:"margin_used_pct"`   // Margin usage rate
	PositionCount    int     `json:"position_count"`    // Number of positions
}

// CandidateCoin candidate coin (from coin pool)
type CandidateCoin struct {
	Symbol  string   `json:"symbol"`
	Sources []string `json:"sources"` // Sources: "ai500" and/or "oi_top"
}

// OITopData open interest growth top data (for AI decision reference)
type OITopData struct {
	Rank              int     // OI Top ranking
	OIDeltaPercent    float64 // Open interest change percentage (1 hour)
	OIDeltaValue      float64 // Open interest change value
	PriceDeltaPercent float64 // Price change percentage
}

// TradingStats trading statistics (for AI input)
type TradingStats struct {
	TotalTrades    int     `json:"total_trades"`     // Total number of trades (closed)
	WinRate        float64 `json:"win_rate"`         // Win rate (%)
	ProfitFactor   float64 `json:"profit_factor"`    // Profit factor
	SharpeRatio    float64 `json:"sharpe_ratio"`     // Sharpe ratio
	TotalPnL       float64 `json:"total_pnl"`        // Total profit/loss
	AvgWin         float64 `json:"avg_win"`          // Average win
	AvgLoss        float64 `json:"avg_loss"`         // Average loss
	MaxDrawdownPct float64 `json:"max_drawdown_pct"` // Maximum drawdown (%)
}

// RecentOrder recently completed order (for AI input)
type RecentOrder struct {
	Symbol       string  `json:"symbol"`        // Trading pair
	Side         string  `json:"side"`          // long/short
	EntryPrice   float64 `json:"entry_price"`   // Entry price
	ExitPrice    float64 `json:"exit_price"`    // Exit price
	RealizedPnL  float64 `json:"realized_pnl"`  // Realized profit/loss
	PnLPct       float64 `json:"pnl_pct"`       // Profit/loss percentage
	EntryTime    string  `json:"entry_time"`    // Entry time
	ExitTime     string  `json:"exit_time"`     // Exit time
	HoldDuration string  `json:"hold_duration"` // Hold duration, e.g. "2h30m"
}

// Context trading context (complete information passed to AI)
type Context struct {
	CurrentTime         string                             `json:"current_time"`
	RuntimeMinutes      int                                `json:"runtime_minutes"`
	CallCount           int                                `json:"call_count"`
	Account             AccountInfo                        `json:"account"`
	Positions           []PositionInfo                     `json:"positions"`
	CandidateCoins      []CandidateCoin                    `json:"candidate_coins"`
	PromptVariant       string                             `json:"prompt_variant,omitempty"`
	TradingStats        *TradingStats                      `json:"trading_stats,omitempty"`
	RecentOrders        []RecentOrder                      `json:"recent_orders,omitempty"`
	MarketDataMap       map[string]*market.Data            `json:"-"`
	MultiTFMarket       map[string]map[string]*market.Data `json:"-"`
	OITopDataMap        map[string]*OITopData              `json:"-"`
	QuantDataMap        map[string]*QuantData              `json:"-"`
	BinanceQuantDataMap map[string]*BinanceQuantData       `json:"-"`
	OIRankingData       *nofxos.OIRankingData              `json:"-"` // Market-wide OI ranking data
	NetFlowRankingData  *nofxos.NetFlowRankingData         `json:"-"` // Market-wide fund flow ranking data
	PriceRankingData    *nofxos.PriceRankingData           `json:"-"` // Market-wide price gainers/losers
	BTCETHLeverage      int                                `json:"-"`
	AltcoinLeverage     int                                `json:"-"`
	Timeframes          []string                           `json:"-"`
	ExchangeName        string                             `json:"-"` // Exchange identifier for direct kline feed
	DebugDir            string                             `json:"-"` // If set, ComputeSignals writes per-symbol Markdown debug reports here
}

// Decision AI trading decision
type Decision struct {
	Symbol string `json:"symbol"`
	Action string `json:"action"` // Standard: "open_long", "open_short", "close_long", "close_short", "hold", "wait"
	// Grid actions: "place_buy_limit", "place_sell_limit", "cancel_order", "cancel_all_orders", "pause_grid", "resume_grid", "adjust_grid"

	// Opening position parameters
	Leverage        int     `json:"leverage,omitempty"`
	PositionSizeUSD float64 `json:"position_size_usd,omitempty"`
	StopLoss        float64 `json:"stop_loss,omitempty"`
	TakeProfit      float64 `json:"take_profit,omitempty"`

	// Grid trading parameters
	Price      float64 `json:"price,omitempty"`       // Limit order price (for grid)
	Quantity   float64 `json:"quantity,omitempty"`    // Order quantity (for grid)
	LevelIndex int     `json:"level_index,omitempty"` // Grid level index
	OrderID    string  `json:"order_id,omitempty"`    // Order ID (for cancel)

	// Common parameters
	Confidence int     `json:"confidence,omitempty"` // Confidence level (0-100)
	RiskUSD    float64 `json:"risk_usd,omitempty"`   // Maximum USD risk
	Reasoning  string  `json:"reasoning"`
}

// FullDecision AI's complete decision (including chain of thought)
type FullDecision struct {
	SystemPrompt        string     `json:"system_prompt"`
	UserPrompt          string     `json:"user_prompt"`
	CoTTrace            string     `json:"cot_trace"`
	Decisions           []Decision `json:"decisions"`
	RawResponse         string     `json:"raw_response"`
	Timestamp           time.Time  `json:"timestamp"`
	AIRequestDurationMs int64      `json:"ai_request_duration_ms,omitempty"`
}

// QuantData quantitative data structure (fund flow, position changes, price changes)
type QuantData struct {
	Symbol      string             `json:"symbol"`
	Price       float64            `json:"price"`
	Netflow     *NetflowData       `json:"netflow,omitempty"`
	OI          map[string]*OIData `json:"oi,omitempty"`
	PriceChange map[string]float64 `json:"price_change,omitempty"`
}

type NetflowData struct {
	Institution *FlowTypeData `json:"institution,omitempty"`
	Personal    *FlowTypeData `json:"personal,omitempty"`
}

type FlowTypeData struct {
	Future map[string]float64 `json:"future,omitempty"`
	Spot   map[string]float64 `json:"spot,omitempty"`
}

type OIData struct {
	CurrentOI float64                 `json:"current_oi"`
	Delta     map[string]*OIDeltaData `json:"delta,omitempty"`
}

type OIDeltaData struct {
	OIDelta        float64 `json:"oi_delta"`
	OIDeltaValue   float64 `json:"oi_delta_value"`
	OIDeltaPercent float64 `json:"oi_delta_percent"`
}

// BinanceQuantData free Binance quant data per symbol (OI, price change, long/short ratio)
type BinanceQuantData struct {
	Symbol         string  `json:"symbol"`
	PriceChange24h float64 `json:"price_change_24h"`
	QuoteVolume24h float64 `json:"quote_volume_24h"`
	OpenInterest   float64 `json:"open_interest"`
	LongShortRatio float64 `json:"long_short_ratio"` // top traders account long/short ratio
}

// ============================================================================
// StrategyEngine - Core Strategy Execution Engine
// ============================================================================

// StrategyEngine strategy execution engine
type StrategyEngine struct {
	config            *store.StrategyConfig
	nofxosClient      *nofxos.Client
	ai500CycleCounter int
	cachedAI500Coins  []CandidateCoin
	ai500CycleMutex   sync.Mutex

	// A/B test variant for prompt testing ("" or "a" = default, "b" = variant B)
	abVariant string

	// Per-paid-endpoint cache state (mirrors AI500 pattern).
	// cycleCount <= 0 → use type default; == 1 → no cache; >= 2 → reuse cache for cycleCount-1 cycles.
	quantDataCycleCounter int
	cachedQuantData       map[string]*QuantData
	quantDataCycleMutex   sync.Mutex

	oiRankingCycleCounter int
	cachedOIRankingData   *nofxos.OIRankingData
	oiRankingCycleMutex   sync.Mutex

	netFlowRankingCycleCounter int
	cachedNetFlowRankingData   *nofxos.NetFlowRankingData
	netFlowRankingCycleMutex   sync.Mutex

	priceRankingCycleCounter int
	cachedPriceRankingData   *nofxos.PriceRankingData
	priceRankingCycleMutex   sync.Mutex

	// deadSymbols tracks symbols whose quant data returned 404 (not found) to avoid
	// burning x402 payments on every cycle. Entries expire after deadSymbolsTTL.
	deadSymbols      map[string]time.Time
	deadSymbolsMutex sync.RWMutex
	deadSymbolsTTL   time.Duration
}

// NewStrategyEngine creates strategy execution engine.
// claw402WalletKey is optional — if provided, nofxos data requests are routed through claw402.
func NewStrategyEngine(config *store.StrategyConfig, claw402WalletKey ...string) *StrategyEngine {
	// Create NofxOS client with API key from config
	apiKey := config.Indicators.NofxOSAPIKey
	if apiKey == "" {
		apiKey = nofxos.DefaultAuthKey
	}
	client := nofxos.NewClient(nofxos.DefaultBaseURL, apiKey)

	// If claw402 wallet key is provided (from trader's AI config), route through claw402
	walletKey := ""
	if len(claw402WalletKey) > 0 {
		walletKey = claw402WalletKey[0]
	}
	if walletKey == "" {
		walletKey = os.Getenv("CLAW402_WALLET_KEY")
	}
	if walletKey != "" {
		claw402URL := os.Getenv("CLAW402_URL")
		if claw402URL == "" {
			claw402URL = "https://claw402.ai"
		}
		claw402Client, err := nofxos.NewClaw402DataClient(claw402URL, walletKey, &logger.MCPLogger{})
		if err == nil {
			client.SetClaw402(claw402Client)
			logger.Infof("🔗 NofxOS data routed through claw402 (%s)", claw402URL)
		} else {
			logger.Warnf("⚠️ Failed to init claw402 data client: %v (using direct nofxos.ai)", err)
		}
	}

	return &StrategyEngine{
		config:         config,
		nofxosClient:   client,
		deadSymbols:    make(map[string]time.Time),
		deadSymbolsTTL: 6 * time.Hour,
	}
}

// SetABVariant sets the A/B test variant for prompt generation.
func (e *StrategyEngine) SetABVariant(v string) {
	e.abVariant = v
}

// GetABVariant returns the current A/B test variant.
func (e *StrategyEngine) GetABVariant() string {
	return e.abVariant
}

// GetRiskControlConfig gets risk control configuration
func (e *StrategyEngine) GetRiskControlConfig() store.RiskControlConfig {
	return e.config.RiskControl
}

// GetLanguage returns the language from config or falls back to auto-detection
func (e *StrategyEngine) GetLanguage() Language {
	switch e.config.Language {
	case "zh":
		return LangChinese
	case "en":
		return LangEnglish
	default:
		// Fall back to auto-detection from prompt content for backward compatibility
		return detectLanguage(e.config.PromptSections.RoleDefinition)
	}
}

// GetConfig gets complete strategy configuration
func (e *StrategyEngine) GetConfig() *store.StrategyConfig {
	return e.config
}

// ============================================================================
// Candidate Coins
// ============================================================================

// GetCandidateCoins gets candidate coins based on strategy configuration
func (e *StrategyEngine) GetCandidateCoins() ([]CandidateCoin, error) {
	var candidates []CandidateCoin
	symbolSources := make(map[string][]string)

	coinSource := e.config.CoinSource

	switch coinSource.SourceType {
	case "static":
		for _, symbol := range coinSource.StaticCoins {
			symbol = market.Normalize(symbol)
			candidates = append(candidates, CandidateCoin{
				Symbol:  symbol,
				Sources: []string{"static"},
			})
		}

		return e.filterExcludedCoins(candidates), nil

	case "ai500":
		// Check use_ai500 flag; if false, fall back to static coins
		if !coinSource.UseAI500 {
			logger.Infof("⚠️  source_type is 'ai500' but use_ai500 is false, falling back to static coins")
			for _, symbol := range coinSource.StaticCoins {
				symbol = market.Normalize(symbol)
				candidates = append(candidates, CandidateCoin{
					Symbol:  symbol,
					Sources: []string{"static"},
				})
			}
			return e.filterExcludedCoins(candidates), nil
		}
		coins, err := e.getAI500CoinsWithCycle(coinSource.AI500Limit, coinSource.AI500CycleCount)
		if err != nil {
			return nil, err
		}
		// Empty list is a normal condition, return directly
		return e.filterExcludedCoins(coins), nil

	case "oi_top":
		// Check use_oi_top flag; if false, fall back to static coins
		if !coinSource.UseOITop {
			logger.Infof("⚠️  source_type is 'oi_top' but use_oi_top is false, falling back to static coins")
			for _, symbol := range coinSource.StaticCoins {
				symbol = market.Normalize(symbol)
				candidates = append(candidates, CandidateCoin{
					Symbol:  symbol,
					Sources: []string{"static"},
				})
			}
			return e.filterExcludedCoins(candidates), nil
		}
		coins, err := e.getOITopCoins(coinSource.OITopLimit)
		if err != nil {
			return nil, err
		}
		// Empty list is a normal condition, return directly
		return e.filterExcludedCoins(coins), nil

	case "oi_low":
		// OI decrease ranking, suitable for short positions
		if !coinSource.UseOILow {
			logger.Infof("⚠️  source_type is 'oi_low' but use_oi_low is false, falling back to static coins")
			for _, symbol := range coinSource.StaticCoins {
				symbol = market.Normalize(symbol)
				candidates = append(candidates, CandidateCoin{
					Symbol:  symbol,
					Sources: []string{"static"},
				})
			}
			return e.filterExcludedCoins(candidates), nil
		}
		coins, err := e.getOILowCoins(coinSource.OILowLimit)
		if err != nil {
			return nil, err
		}
		// Empty list is a normal condition, return directly
		return e.filterExcludedCoins(coins), nil

	case "hyper_all":
		// All Hyperliquid perp coins
		if !coinSource.UseHyperAll {
			logger.Infof("⚠️  source_type is 'hyper_all' but use_hyper_all is false, falling back to static coins")
			for _, symbol := range coinSource.StaticCoins {
				symbol = market.Normalize(symbol)
				candidates = append(candidates, CandidateCoin{
					Symbol:  symbol,
					Sources: []string{"static"},
				})
			}
			return e.filterExcludedCoins(candidates), nil
		}
		coins, err := e.getHyperAllCoins()
		if err != nil {
			return nil, err
		}
		return e.filterExcludedCoins(coins), nil

	case "hyper_main":
		// Top N Hyperliquid coins by 24h volume
		if !coinSource.UseHyperMain {
			logger.Infof("⚠️  source_type is 'hyper_main' but use_hyper_main is false, falling back to static coins")
			for _, symbol := range coinSource.StaticCoins {
				symbol = market.Normalize(symbol)
				candidates = append(candidates, CandidateCoin{
					Symbol:  symbol,
					Sources: []string{"static"},
				})
			}
			return e.filterExcludedCoins(candidates), nil
		}
		coins, err := e.getHyperMainCoins(coinSource.HyperMainLimit)
		if err != nil {
			return nil, err
		}
		return e.filterExcludedCoins(coins), nil

	case "binance_top":
		// Top N Binance coins by 24h momentum (free API)
		if !coinSource.UseBinanceTop {
			logger.Infof("⚠️  source_type is 'binance_top' but use_binance_top is false, falling back to static coins")
			for _, symbol := range coinSource.StaticCoins {
				symbol = market.Normalize(symbol)
				candidates = append(candidates, CandidateCoin{
					Symbol:  symbol,
					Sources: []string{"static"},
				})
			}
			return e.filterExcludedCoins(candidates), nil
		}
		coins, err := e.getBinanceTopCoins(coinSource.BinanceTopLimit)
		if err != nil {
			return nil, err
		}
		return e.filterExcludedCoins(coins), nil

	case "smart_screen":
		// 3-layer filtered coins: liquidity + multi-dim scoring + top-N
		if !coinSource.UseSmartScreen {
			logger.Infof("⚠️  source_type is 'smart_screen' but use_smart_screen is false, falling back to static coins")
			for _, symbol := range coinSource.StaticCoins {
				symbol = market.Normalize(symbol)
				candidates = append(candidates, CandidateCoin{
					Symbol:  symbol,
					Sources: []string{"static"},
				})
			}
			return e.filterExcludedCoins(candidates), nil
		}
		coins, err := e.getSmartScreenCoins(coinSource.SmartScreenLimit)
		if err != nil {
			return nil, err
		}
		return coins, nil

	case "mixed":
		if coinSource.UseAI500 {
			poolCoins, err := e.getAI500CoinsWithCycle(coinSource.AI500Limit, coinSource.AI500CycleCount)
			if err != nil {
				logger.Infof("⚠️  Failed to get AI500 coins: %v", err)
			} else {
				for _, coin := range poolCoins {
					symbolSources[coin.Symbol] = append(symbolSources[coin.Symbol], "ai500")
				}
			}
		}

		if coinSource.UseOITop {
			oiCoins, err := e.getOITopCoins(coinSource.OITopLimit)
			if err != nil {
				logger.Infof("⚠️  Failed to get OI Top: %v", err)
			} else {
				for _, coin := range oiCoins {
					symbolSources[coin.Symbol] = append(symbolSources[coin.Symbol], "oi_top")
				}
			}
		}

		if coinSource.UseOILow {
			oiLowCoins, err := e.getOILowCoins(coinSource.OILowLimit)
			if err != nil {
				logger.Infof("⚠️  Failed to get OI Low: %v", err)
			} else {
				for _, coin := range oiLowCoins {
					symbolSources[coin.Symbol] = append(symbolSources[coin.Symbol], "oi_low")
				}
			}
		}

		if coinSource.UseHyperAll {
			hyperCoins, err := e.getHyperAllCoins()
			if err != nil {
				logger.Infof("⚠️  Failed to get Hyperliquid All coins: %v", err)
			} else {
				for _, coin := range hyperCoins {
					symbolSources[coin.Symbol] = append(symbolSources[coin.Symbol], "hyper_all")
				}
			}
		}

		if coinSource.UseHyperMain {
			hyperMainCoins, err := e.getHyperMainCoins(coinSource.HyperMainLimit)
			if err != nil {
				logger.Infof("⚠️  Failed to get Hyperliquid Main coins: %v", err)
			} else {
				for _, coin := range hyperMainCoins {
					symbolSources[coin.Symbol] = append(symbolSources[coin.Symbol], "hyper_main")
				}
			}
		}

		if coinSource.UseBinanceTop {
			binanceCoins, err := e.getBinanceTopCoins(coinSource.BinanceTopLimit)
			if err != nil {
				logger.Infof("⚠️  Failed to get Binance Top coins: %v", err)
			} else {
				for _, coin := range binanceCoins {
					symbolSources[coin.Symbol] = append(symbolSources[coin.Symbol], "binance_top")
				}
			}
		}

		if coinSource.UseSmartScreen {
			screenCoins, err := e.getSmartScreenCoins(coinSource.SmartScreenLimit)
			if err != nil {
				logger.Infof("⚠️  Failed to get Smart Screen coins: %v", err)
			} else {
				for _, coin := range screenCoins {
					symbolSources[coin.Symbol] = append(symbolSources[coin.Symbol], "smart_screen")
				}
			}
		}

		for _, symbol := range coinSource.StaticCoins {
			symbol = market.Normalize(symbol)
			if _, exists := symbolSources[symbol]; !exists {
				symbolSources[symbol] = []string{"static"}
			} else {
				symbolSources[symbol] = append(symbolSources[symbol], "static")
			}
		}

		for symbol, sources := range symbolSources {
			candidates = append(candidates, CandidateCoin{
				Symbol:  symbol,
				Sources: sources,
			})
		}
		return e.filterExcludedCoins(candidates), nil

	default:
		return nil, fmt.Errorf("unknown coin source type: %s", coinSource.SourceType)
	}
}

// filterExcludedCoins removes excluded coins from the candidates list
func (e *StrategyEngine) filterExcludedCoins(candidates []CandidateCoin) []CandidateCoin {
	// Also filter out xyz dex assets (stocks/forex/commodities — not tradable on crypto exchanges)
	filtered := make([]CandidateCoin, 0, len(candidates))
	for _, c := range candidates {
		if market.IsXyzDexAsset(c.Symbol) {
			logger.Infof("   🚫 %s excluded: xyz dex asset not supported on crypto exchange", c.Symbol)
			continue
		}
		filtered = append(filtered, c)
	}

	if len(e.config.CoinSource.ExcludedCoins) == 0 {
		return filtered
	}

	// Build excluded set for O(1) lookup
	excluded := make(map[string]bool)
	for _, coin := range e.config.CoinSource.ExcludedCoins {
		normalized := market.Normalize(coin)
		excluded[normalized] = true
	}

	// Filter out excluded coins from the already xyz-filtered list
	afterExcluded := make([]CandidateCoin, 0, len(filtered))
	for _, c := range filtered {
		if !excluded[c.Symbol] {
			afterExcluded = append(afterExcluded, c)
		} else {
			logger.Infof("🚫 Excluded coin: %s", c.Symbol)
		}
	}

	return afterExcluded
}

func (e *StrategyEngine) getAI500Coins(limit int) ([]CandidateCoin, error) {
	if limit <= 0 {
		limit = 30
	}

	symbols, err := e.nofxosClient.GetTopRatedCoins(limit)
	if err != nil {
		return nil, err
	}

	var candidates []CandidateCoin
	for _, symbol := range symbols {
		candidates = append(candidates, CandidateCoin{
			Symbol:  symbol,
			Sources: []string{"ai500"},
		})
	}
	return candidates, nil
}

func (e *StrategyEngine) getAI500CoinsWithCycle(limit int, cycleCount int) ([]CandidateCoin, error) {
	if cycleCount <= 1 {
		return e.getAI500Coins(limit)
	}

	e.ai500CycleMutex.Lock()
	defer e.ai500CycleMutex.Unlock()

	e.ai500CycleCounter++
	if (e.ai500CycleCounter-1)%cycleCount != 0 {
		if len(e.cachedAI500Coins) > 0 {
			logger.Infof("📋 AI500 cycle %d/%d: using cached %d coins", e.ai500CycleCounter, cycleCount, len(e.cachedAI500Coins))
			return e.cachedAI500Coins, nil
		}
	}

	coins, err := e.getAI500Coins(limit)
	if err != nil {
		if len(e.cachedAI500Coins) > 0 {
			logger.Infof("⚠️ AI500 fetch failed, using cached %d coins", len(e.cachedAI500Coins))
			return e.cachedAI500Coins, nil
		}
		return nil, err
	}

	e.cachedAI500Coins = coins
	logger.Infof("📋 AI500 cycle %d/%d: fetched and cached %d coins", e.ai500CycleCounter, cycleCount, len(coins))
	return coins, nil
}

func (e *StrategyEngine) getOITopCoins(limit int) ([]CandidateCoin, error) {
	if limit <= 0 {
		limit = 10
	}

	positions, err := e.nofxosClient.GetOITopPositions()
	if err != nil {
		return nil, err
	}

	var candidates []CandidateCoin
	for i, pos := range positions {
		if i >= limit {
			break
		}
		symbol := market.Normalize(pos.Symbol)
		candidates = append(candidates, CandidateCoin{
			Symbol:  symbol,
			Sources: []string{"oi_top"},
		})
	}
	return candidates, nil
}

func (e *StrategyEngine) getOILowCoins(limit int) ([]CandidateCoin, error) {
	if limit <= 0 {
		limit = 10
	}

	positions, err := e.nofxosClient.GetOILowPositions()
	if err != nil {
		return nil, err
	}

	var candidates []CandidateCoin
	for i, pos := range positions {
		if i >= limit {
			break
		}
		symbol := market.Normalize(pos.Symbol)
		candidates = append(candidates, CandidateCoin{
			Symbol:  symbol,
			Sources: []string{"oi_low"},
		})
	}
	return candidates, nil
}

// getHyperAllCoins returns all available Hyperliquid perpetual coins
func (e *StrategyEngine) getHyperAllCoins() ([]CandidateCoin, error) {
	ctx := context.Background()
	symbols, err := hyperliquid.GetAllCoinSymbols(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to get Hyperliquid coins: %w", err)
	}

	var candidates []CandidateCoin
	for _, symbol := range symbols {
		// Add USDT suffix for compatibility
		normalizedSymbol := market.Normalize(symbol + "USDT")
		candidates = append(candidates, CandidateCoin{
			Symbol:  normalizedSymbol,
			Sources: []string{"hyper_all"},
		})
	}
	logger.Infof("✅ Loaded %d Hyperliquid coins (hyper_all)", len(candidates))
	return candidates, nil
}

// getHyperMainCoins returns top N Hyperliquid coins by 24h volume
func (e *StrategyEngine) getHyperMainCoins(limit int) ([]CandidateCoin, error) {
	if limit <= 0 {
		limit = 20
	}

	ctx := context.Background()
	symbols, err := hyperliquid.GetMainCoinSymbols(ctx, limit)
	if err != nil {
		return nil, fmt.Errorf("failed to get Hyperliquid main coins: %w", err)
	}

	var candidates []CandidateCoin
	for _, symbol := range symbols {
		// Add USDT suffix for compatibility
		normalizedSymbol := market.Normalize(symbol + "USDT")
		candidates = append(candidates, CandidateCoin{
			Symbol:  normalizedSymbol,
			Sources: []string{"hyper_main"},
		})
	}
	logger.Infof("✅ Loaded %d Hyperliquid main coins (hyper_main) by 24h volume", len(candidates))
	return candidates, nil
}

// getBinanceTopCoins returns top N Binance futures coins by 24h momentum (free API)
// Scoring: combines price change magnitude with volume to find high-momentum liquid coins
func (e *StrategyEngine) getBinanceTopCoins(limit int) ([]CandidateCoin, error) {
	if limit <= 0 {
		limit = 5
	}

	client := market.NewAPIClient()
	tickers, err := client.Get24hTickers()
	if err != nil {
		return nil, fmt.Errorf("failed to get Binance 24h tickers: %w", err)
	}

	// Filter USDT perpetuals with sufficient liquidity and score by momentum
	type scoredCoin struct {
		symbol string
		score  float64
	}
	var scored []scoredCoin

	for _, t := range tickers {
		// Only USDT perpetuals
		if !strings.HasSuffix(t.Symbol, "USDT") {
			continue
		}
		// Skip stablecoin pairs
		base := strings.TrimSuffix(t.Symbol, "USDT")
		if base == "USDC" || base == "BUSD" || base == "FDUSD" || base == "TUSD" {
			continue
		}

		priceChangePct, _ := strconv.ParseFloat(t.PriceChangePercent, 64)
		quoteVolume, _ := strconv.ParseFloat(t.QuoteVolume, 64)

		// Minimum liquidity threshold: 10M USDT 24h volume
		if quoteVolume < 10_000_000 {
			continue
		}

		// Score = |price change %| * log(quote volume)
		// This favors coins with large moves AND high liquidity
		score := math.Abs(priceChangePct) * math.Log(quoteVolume)
		scored = append(scored, scoredCoin{symbol: t.Symbol, score: score})
	}

	// Sort by score descending
	sort.Slice(scored, func(i, j int) bool {
		return scored[i].score > scored[j].score
	})

	var candidates []CandidateCoin
	for i := 0; i < len(scored) && i < limit; i++ {
		symbol := market.Normalize(scored[i].symbol)
		candidates = append(candidates, CandidateCoin{
			Symbol:  symbol,
			Sources: []string{"binance_top"},
		})
	}

	logger.Infof("✅ Selected %d Binance Top coins by 24h momentum (free API)", len(candidates))
	return candidates, nil
}

// getSmartScreenCoins returns top N coins through 3-layer filtering (free Binance API)
// Layer 1: Liquidity hard threshold — 24h quote volume >= 100M USDT
// Layer 2: Multi-dimensional scoring — momentum * volatility * funding extremity
// Layer 3: Top-N selection with configurable limit
func (e *StrategyEngine) getSmartScreenCoins(limit int) ([]CandidateCoin, error) {
	if limit <= 0 {
		limit = 5
	}

	client := market.NewAPIClient()
	tickers, err := client.Get24hTickers()
	if err != nil {
		return nil, fmt.Errorf("failed to get Binance 24h tickers: %w", err)
	}

	type scoredCoin struct {
		symbol     string
		score      float64
		momentum   float64
		volatility float64
		funding    float64
	}
	var scored []scoredCoin

	// Layer 1: liquidity filter + collect symbols for funding batch fetch
	const minVolume = 100_000_000 // 100M USDT
	var filteredSymbols []string
	for _, t := range tickers {
		if !strings.HasSuffix(t.Symbol, "USDT") {
			continue
		}
		base := strings.TrimSuffix(t.Symbol, "USDT")
		if base == "USDC" || base == "BUSD" || base == "FDUSD" || base == "TUSD" {
			continue
		}
		quoteVolume, _ := strconv.ParseFloat(t.QuoteVolume, 64)
		if quoteVolume < minVolume {
			continue
		}
		filteredSymbols = append(filteredSymbols, t.Symbol)
	}

	// Batch fetch funding rates for filtered symbols
	fundingMap := make(map[string]float64)
	if len(filteredSymbols) > 0 {
		url := "https://fapi.binance.com/fapi/v1/premiumIndex"
		resp, err := client.GetRaw(url)
		if err == nil {
			defer resp.Body.Close()
			body, _ := io.ReadAll(resp.Body)
			var premiums []struct {
				Symbol          string `json:"symbol"`
				LastFundingRate string `json:"lastFundingRate"`
			}
			if json.Unmarshal(body, &premiums) == nil {
				for _, p := range premiums {
					rate, _ := strconv.ParseFloat(p.LastFundingRate, 64)
					fundingMap[p.Symbol] = rate
				}
			}
		}
	}

	// Layer 2: multi-dimensional scoring
	for _, t := range tickers {
		if !strings.HasSuffix(t.Symbol, "USDT") {
			continue
		}
		base := strings.TrimSuffix(t.Symbol, "USDT")
		if base == "USDC" || base == "BUSD" || base == "FDUSD" || base == "TUSD" {
			continue
		}

		quoteVolume, _ := strconv.ParseFloat(t.QuoteVolume, 64)
		if quoteVolume < minVolume {
			continue
		}

		priceChangePct, _ := strconv.ParseFloat(t.PriceChangePercent, 64)
		openPrice, _ := strconv.ParseFloat(t.OpenPrice, 64)
		highPrice, _ := strconv.ParseFloat(t.HighPrice, 64)
		lowPrice, _ := strconv.ParseFloat(t.LowPrice, 64)
		lastPrice, _ := strconv.ParseFloat(t.LastPrice, 64)

		// Momentum: absolute price change %
		momentum := math.Abs(priceChangePct)
		if momentum < 0.1 {
			momentum = 0.1 // floor to avoid zero scores for completely flat coins
		}

		// Volatility: (high - low) / open as percentage
		var volatility float64
		if openPrice > 0 {
			volatility = (highPrice - lowPrice) / openPrice * 100
		}
		if volatility < 0.1 {
			volatility = 0.1
		}

		// Hard exclusion 1: extreme volatility (>30% daily) — unsuitable for systematic trading with stops
		if volatility > 30.0 {
			logger.Infof("   🚫 %s excluded: volatility %.1f%% > 30%% (casino coin)", t.Symbol, volatility)
			continue
		}

		// Hard exclusion 2: ultra-low price (<0.01 USDT) — typically micro-cap, easily manipulated
		if lastPrice > 0 && lastPrice < 0.01 {
			logger.Infof("   🚫 %s excluded: price %.4f < 0.01 (micro-cap manipulation risk)", t.Symbol, lastPrice)
			continue
		}

		// Hard exclusion 3: xyz dex asset (stock/forex/commodity) — not tradable on Binance Futures
		if market.IsXyzDexAsset(t.Symbol) {
			logger.Infof("   🚫 %s excluded: xyz dex asset not supported on Binance", t.Symbol)
			continue
		}

		// Cap effective volatility at 20% for scoring — beyond 20% the risk/reward degrades for this framework
		effectiveVol := volatility
		if effectiveVol > 20.0 {
			effectiveVol = 20.0
		}

		// Funding extremity: |funding rate| amplified; extreme funding = crowded positioning = potential reversal or continuation fuel
		funding := math.Abs(fundingMap[t.Symbol])
		fundingFactor := 1.0 + funding*100 // e.g. 0.01 funding -> 2.0x multiplier

		// Combined score: momentum * effectiveVol * fundingFactor * log(volume)
		// Log-scale volume dampening to prevent volume alone from dominating
		score := momentum * effectiveVol * fundingFactor * math.Log(quoteVolume)

		scored = append(scored, scoredCoin{
			symbol:     t.Symbol,
			score:      score,
			momentum:   momentum,
			volatility: volatility,
			funding:    funding,
		})
	}

	// Sort by score descending
	sort.Slice(scored, func(i, j int) bool {
		return scored[i].score > scored[j].score
	})

	// Build excluded set for backfill — skip excluded coins during selection
	excludedSet := make(map[string]bool)
	for _, c := range e.config.CoinSource.ExcludedCoins {
		excludedSet[market.Normalize(c)] = true
	}

	// Weighted random sampling from the pool
	// Pool size: 4x the limit, at least 15, capped by available coins
	poolSize := limit * 4
	if poolSize < 15 {
		poolSize = 15
	}
	if poolSize > len(scored) {
		poolSize = len(scored)
	}
	pool := scored[:poolSize]

	// Filter out excluded coins from pool, keeping weights in sync
	var filteredPool []scoredCoin
	filteredWeights := make([]float64, 0, len(pool))
	filteredTotalWeight := 0.0
	for _, c := range pool {
		if excludedSet[market.Normalize(c.symbol)] {
			continue
		}
		filteredPool = append(filteredPool, c)
		w := math.Sqrt(c.score)
		filteredWeights = append(filteredWeights, w)
		filteredTotalWeight += w
	}

	// Weighted random sampling from the filtered (non-excluded) pool
	selected := make(map[int]bool)
	remainingWeight := filteredTotalWeight
	for len(selected) < limit && len(selected) < len(filteredPool) {
		if remainingWeight <= 0 {
			break
		}
		r := rand.Float64() * remainingWeight
		cum := 0.0
		for i := range filteredPool {
			if selected[i] {
				continue
			}
			cum += filteredWeights[i]
			if cum >= r {
				selected[i] = true
				remainingWeight -= filteredWeights[i]
				break
			}
		}
	}

	var candidates []CandidateCoin
	rank := 0
	for i := range filteredPool {
		if !selected[i] {
			continue
		}
		rank++
		symbol := market.Normalize(filteredPool[i].symbol)
		candidates = append(candidates, CandidateCoin{
			Symbol:  symbol,
			Sources: []string{"smart_screen"},
		})
		logger.Infof("   📊 smart_screen #%d: %s | score=%.1f momentum=%.2f%% vol=%.2f%% funding=%.4f%%",
			rank, filteredPool[i].symbol, filteredPool[i].score, filteredPool[i].momentum, filteredPool[i].volatility, filteredPool[i].funding*100)
	}

	logger.Infof("✅ Selected %d Smart Screen coins (volume≥100M, vol≤30%%, price≥0.01, weighted random from pool of %d)", len(candidates), poolSize)
	return candidates, nil
}

// ============================================================================
// External & Quant Data
// ============================================================================

// FetchMarketData fetches market data based on strategy configuration
func (e *StrategyEngine) FetchMarketData(symbol string) (*market.Data, error) {
	return market.Get(symbol)
}

// FetchExternalData fetches external data sources
func (e *StrategyEngine) FetchExternalData() (map[string]interface{}, error) {
	externalData := make(map[string]interface{})

	for _, source := range e.config.Indicators.ExternalDataSources {
		data, err := e.fetchSingleExternalSource(source)
		if err != nil {
			logger.Infof("⚠️  Failed to fetch external data source [%s]: %v", source.Name, err)
			continue
		}
		externalData[source.Name] = data
	}

	return externalData, nil
}

func (e *StrategyEngine) fetchSingleExternalSource(source store.ExternalDataSource) (interface{}, error) {
	// SSRF Protection: Validate URL before making request
	if err := security.ValidateURL(source.URL); err != nil {
		return nil, fmt.Errorf("external source URL validation failed: %w", err)
	}

	timeout := time.Duration(source.RefreshSecs) * time.Second
	if timeout == 0 {
		timeout = 30 * time.Second
	}

	// Use SSRF-safe HTTP client
	client := security.SafeHTTPClient(timeout)

	req, err := http.NewRequest(source.Method, source.URL, nil)
	if err != nil {
		return nil, err
	}

	for k, v := range source.Headers {
		req.Header.Set(k, v)
	}

	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}

	var result interface{}
	if err := json.Unmarshal(body, &result); err != nil {
		return nil, err
	}

	if source.DataPath != "" {
		result = extractJSONPath(result, source.DataPath)
	}

	return result, nil
}

func extractJSONPath(data interface{}, path string) interface{} {
	parts := strings.Split(path, ".")
	current := data

	for _, part := range parts {
		if m, ok := current.(map[string]interface{}); ok {
			current = m[part]
		} else {
			return nil
		}
	}

	return current
}

// FetchQuantData fetches quantitative data for a single coin
func (e *StrategyEngine) FetchQuantData(symbol string) (*QuantData, error) {
	if !e.config.Indicators.EnableQuantData {
		return nil, nil
	}

	// Use nofxos client with unified API key
	include := "oi,price"
	if e.config.Indicators.EnableQuantNetflow {
		include = "netflow,oi,price"
	}

	nofxosData, err := e.nofxosClient.GetCoinData(symbol, include)
	if err != nil {
		return nil, fmt.Errorf("failed to fetch quant data: %w", err)
	}

	if nofxosData == nil {
		return nil, nil
	}

	// Convert nofxos.QuantData to kernel.QuantData
	quantData := &QuantData{
		Symbol:      nofxosData.Symbol,
		Price:       nofxosData.Price,
		PriceChange: nofxosData.PriceChange,
	}

	// Convert OI data
	if nofxosData.OI != nil {
		quantData.OI = make(map[string]*OIData)
		for exchange, oiData := range nofxosData.OI {
			if oiData != nil {
				kData := &OIData{
					CurrentOI: oiData.CurrentOI,
				}
				if oiData.Delta != nil {
					kData.Delta = make(map[string]*OIDeltaData)
					for dur, delta := range oiData.Delta {
						if delta != nil {
							kData.Delta[dur] = &OIDeltaData{
								OIDelta:        delta.OIDelta,
								OIDeltaValue:   delta.OIDeltaValue,
								OIDeltaPercent: delta.OIDeltaPercent,
							}
						}
					}
				}
				quantData.OI[exchange] = kData
			}
		}
	}

	// Convert Netflow data
	if nofxosData.Netflow != nil {
		quantData.Netflow = &NetflowData{}
		if nofxosData.Netflow.Institution != nil {
			quantData.Netflow.Institution = &FlowTypeData{
				Future: nofxosData.Netflow.Institution.Future,
				Spot:   nofxosData.Netflow.Institution.Spot,
			}
		}
		if nofxosData.Netflow.Personal != nil {
			quantData.Netflow.Personal = &FlowTypeData{
				Future: nofxosData.Netflow.Personal.Future,
				Spot:   nofxosData.Netflow.Personal.Spot,
			}
		}
	}

	return quantData, nil
}

// FetchQuantDataBatch batch fetches quantitative data.
// Symbols that previously returned 404 are skipped for deadSymbolsTTL to avoid
// burning x402 payments on every cycle.
func (e *StrategyEngine) FetchQuantDataBatch(symbols []string) map[string]*QuantData {
	result := make(map[string]*QuantData)

	if !e.config.Indicators.EnableQuantData {
		return result
	}

	symbols = e.filterDeadSymbols(symbols)
	if len(symbols) == 0 {
		return result
	}

	for _, symbol := range symbols {
		data, err := e.FetchQuantData(symbol)
		if err != nil {
			if isNotFoundError(err) {
				e.markDeadSymbol(symbol)
				logger.Infof("📵 %s quant data not found (404), skipping for %v", symbol, e.deadSymbolsTTL)
			} else {
				logger.Infof("⚠️  Failed to fetch quantitative data for %s: %v", symbol, err)
			}
			continue
		}
		if data != nil {
			result[symbol] = data
		}
	}

	return result
}

// filterDeadSymbols removes symbols that recently returned 404 from the request list.
func (e *StrategyEngine) filterDeadSymbols(symbols []string) []string {
	e.deadSymbolsMutex.RLock()
	defer e.deadSymbolsMutex.RUnlock()

	if len(e.deadSymbols) == 0 {
		return symbols
	}

	now := time.Now()
	filtered := make([]string, 0, len(symbols))
	for _, sym := range symbols {
		if t, ok := e.deadSymbols[sym]; ok && now.Sub(t) < e.deadSymbolsTTL {
			continue
		}
		filtered = append(filtered, sym)
	}
	return filtered
}

// markDeadSymbol records a symbol as recently not-found so we skip it for a while.
func (e *StrategyEngine) markDeadSymbol(symbol string) {
	e.deadSymbolsMutex.Lock()
	defer e.deadSymbolsMutex.Unlock()
	if e.deadSymbols == nil {
		e.deadSymbols = make(map[string]time.Time)
	}
	e.deadSymbols[symbol] = time.Now()
}

// isNotFoundError detects 404 / "not found" errors from nofxos/claw402.
func isNotFoundError(err error) bool {
	if err == nil {
		return false
	}
	s := strings.ToLower(err.Error())
	return strings.Contains(s, "status 404") || strings.Contains(s, "not found")
}

// FetchOIRankingData fetches market-wide OI ranking data
func (e *StrategyEngine) FetchOIRankingData() *nofxos.OIRankingData {
	indicators := e.config.Indicators
	if !indicators.EnableOIRanking {
		return nil
	}

	duration := indicators.OIRankingDuration
	if duration == "" {
		duration = "1h"
	}

	limit := indicators.OIRankingLimit
	if limit <= 0 {
		limit = 10
	}

	logger.Infof("📊 Fetching OI ranking data (duration: %s, limit: %d)", duration, limit)

	data, err := e.nofxosClient.GetOIRanking(duration, limit)
	if err != nil {
		logger.Warnf("⚠️  Failed to fetch OI ranking data: %v", err)
		return nil
	}

	logger.Infof("✓ OI ranking data ready: %d top, %d low positions",
		len(data.TopPositions), len(data.LowPositions))

	return data
}

// FetchNetFlowRankingData fetches market-wide NetFlow ranking data
func (e *StrategyEngine) FetchNetFlowRankingData() *nofxos.NetFlowRankingData {
	indicators := e.config.Indicators
	if !indicators.EnableNetFlowRanking {
		return nil
	}

	duration := indicators.NetFlowRankingDuration
	if duration == "" {
		duration = "1h"
	}

	limit := indicators.NetFlowRankingLimit
	if limit <= 0 {
		limit = 10
	}

	logger.Infof("💰 Fetching NetFlow ranking data (duration: %s, limit: %d)", duration, limit)

	data, err := e.nofxosClient.GetNetFlowRanking(duration, limit)
	if err != nil {
		logger.Warnf("⚠️  Failed to fetch NetFlow ranking data: %v", err)
		return nil
	}

	logger.Infof("✓ NetFlow ranking data ready: inst_in=%d, inst_out=%d, retail_in=%d, retail_out=%d",
		len(data.InstitutionFutureTop), len(data.InstitutionFutureLow),
		len(data.PersonalFutureTop), len(data.PersonalFutureLow))

	return data
}

// FetchPriceRankingData fetches market-wide price ranking data (gainers/losers)
func (e *StrategyEngine) FetchPriceRankingData() *nofxos.PriceRankingData {
	indicators := e.config.Indicators
	if !indicators.EnablePriceRanking {
		return nil
	}

	durations := indicators.PriceRankingDuration
	if durations == "" {
		durations = "1h"
	}

	limit := indicators.PriceRankingLimit
	if limit <= 0 {
		limit = 10
	}

	logger.Infof("📈 Fetching Price ranking data (durations: %s, limit: %d)", durations, limit)

	data, err := e.nofxosClient.GetPriceRanking(durations, limit)
	if err != nil {
		logger.Warnf("⚠️  Failed to fetch Price ranking data: %v", err)
		return nil
	}

	logger.Infof("✓ Price ranking data ready for %d durations", len(data.Durations))

	return data
}

// FetchQuantDataBatchWithCycle wraps FetchQuantDataBatch with cycle-based caching.
// cycleCount <= 0 falls back to the default (3); == 1 means no cache; >= 2 reuses
// the previous result for cycleCount-1 cycles before re-fetching.
func (e *StrategyEngine) FetchQuantDataBatchWithCycle(symbols []string, cycleCount int) map[string]*QuantData {
	if cycleCount <= 0 {
		cycleCount = 3
	}
	if cycleCount == 1 {
		return e.FetchQuantDataBatch(symbols)
	}

	e.quantDataCycleMutex.Lock()
	defer e.quantDataCycleMutex.Unlock()

	e.quantDataCycleCounter++
	if (e.quantDataCycleCounter-1)%cycleCount != 0 {
		if len(e.cachedQuantData) > 0 {
			logger.Infof("📋 QuantData cycle %d/%d: using cached %d coins", e.quantDataCycleCounter, cycleCount, len(e.cachedQuantData))
			return e.cachedQuantData
		}
	}

	data := e.FetchQuantDataBatch(symbols)
	if len(data) == 0 {
		if len(e.cachedQuantData) > 0 {
			logger.Infof("⚠️ QuantData fetch empty, using cached %d coins", len(e.cachedQuantData))
			return e.cachedQuantData
		}
		return data
	}

	e.cachedQuantData = data
	logger.Infof("📋 QuantData cycle %d/%d: fetched and cached %d coins", e.quantDataCycleCounter, cycleCount, len(data))
	return data
}

// FetchBinanceQuantDataBatch fetches free Binance quant data (OI, 24h change, long/short ratio) for a batch of symbols.
func (e *StrategyEngine) FetchBinanceQuantDataBatch(symbols []string) map[string]*BinanceQuantData {
	indicators := e.config.Indicators
	if !indicators.EnableBinanceQuant {
		return nil
	}

	result := make(map[string]*BinanceQuantData)
	if len(symbols) == 0 {
		return result
	}

	client := market.NewAPIClient()

	// Pre-fetch all 24h tickers in one call to avoid per-symbol requests
	var tickersMap map[string]market.Ticker24hr
	if indicators.EnableBinanceQuantPrice {
		if tickers, err := client.Get24hTickers(); err == nil {
			tickersMap = make(map[string]market.Ticker24hr, len(tickers))
			for _, t := range tickers {
				tickersMap[t.Symbol] = t
			}
		} else {
			logger.Warnf("⚠️ Failed to fetch Binance 24h tickers for quant data: %v", err)
		}
	}

	const maxConcurrent = 5
	sem := make(chan struct{}, maxConcurrent)
	var wg sync.WaitGroup
	var mu sync.Mutex

	for _, symbol := range symbols {
		wg.Add(1)
		sem <- struct{}{}
		go func(sym string) {
			defer wg.Done()
			defer func() { <-sem }()

			sym = market.Normalize(sym)
			data := &BinanceQuantData{Symbol: sym}
			hasData := false

			// 24h price change + volume
			if indicators.EnableBinanceQuantPrice {
				if t, ok := tickersMap[sym]; ok {
					if pct, err := strconv.ParseFloat(t.PriceChangePercent, 64); err == nil {
						data.PriceChange24h = pct
						hasData = true
					}
					if vol, err := strconv.ParseFloat(t.QuoteVolume, 64); err == nil {
						data.QuoteVolume24h = vol
					}
				}
			}

			// Open Interest
			if indicators.EnableBinanceQuantOI {
				url := fmt.Sprintf("https://fapi.binance.com/fapi/v1/openInterest?symbol=%s", sym)
				if resp, err := client.Client().Get(url); err == nil {
					body, _ := io.ReadAll(resp.Body)
					resp.Body.Close()
					var oiRes struct {
						OpenInterest string `json:"openInterest"`
					}
					if json.Unmarshal(body, &oiRes) == nil {
						if oi, err := strconv.ParseFloat(oiRes.OpenInterest, 64); err == nil {
							data.OpenInterest = oi
							hasData = true
						}
					}
				}
			}

			// Top traders long/short ratio (1h)
			if indicators.EnableBinanceQuantLSR {
				url := fmt.Sprintf("https://fapi.binance.com/fapi/v1/topLongShortAccountRatio?symbol=%s&period=1h&limit=1", sym)
				if resp, err := client.Client().Get(url); err == nil {
					body, _ := io.ReadAll(resp.Body)
					resp.Body.Close()
					var lsrRes []struct {
						LongShortRatio string `json:"longShortRatio"`
					}
					if json.Unmarshal(body, &lsrRes) == nil && len(lsrRes) > 0 {
						if ratio, err := strconv.ParseFloat(lsrRes[0].LongShortRatio, 64); err == nil {
							data.LongShortRatio = ratio
							hasData = true
						}
					}
				}
			}

			if hasData {
				mu.Lock()
				result[sym] = data
				mu.Unlock()
			}
		}(symbol)
	}

	wg.Wait()
	logger.Infof("📊 Fetched Binance free quant data for %d coins", len(result))
	return result
}

// FetchOIRankingDataWithCycle wraps FetchOIRankingData with cycle-based caching.
// Default cycleCount = 3.
func (e *StrategyEngine) FetchOIRankingDataWithCycle(cycleCount int) *nofxos.OIRankingData {
	if cycleCount <= 0 {
		cycleCount = 3
	}
	if cycleCount == 1 {
		return e.FetchOIRankingData()
	}

	e.oiRankingCycleMutex.Lock()
	defer e.oiRankingCycleMutex.Unlock()

	e.oiRankingCycleCounter++
	if (e.oiRankingCycleCounter-1)%cycleCount != 0 {
		if e.cachedOIRankingData != nil {
			logger.Infof("📋 OIRanking cycle %d/%d: using cached data", e.oiRankingCycleCounter, cycleCount)
			return e.cachedOIRankingData
		}
	}

	data := e.FetchOIRankingData()
	if data == nil {
		if e.cachedOIRankingData != nil {
			logger.Infof("⚠️ OIRanking fetch failed, using cached data")
			return e.cachedOIRankingData
		}
		return nil
	}

	e.cachedOIRankingData = data
	logger.Infof("📋 OIRanking cycle %d/%d: fetched and cached", e.oiRankingCycleCounter, cycleCount)
	return data
}

// FetchNetFlowRankingDataWithCycle wraps FetchNetFlowRankingData with cycle-based caching.
// Default cycleCount = 5 (most expensive endpoint, slowest data).
func (e *StrategyEngine) FetchNetFlowRankingDataWithCycle(cycleCount int) *nofxos.NetFlowRankingData {
	if cycleCount <= 0 {
		cycleCount = 5
	}
	if cycleCount == 1 {
		return e.FetchNetFlowRankingData()
	}

	e.netFlowRankingCycleMutex.Lock()
	defer e.netFlowRankingCycleMutex.Unlock()

	e.netFlowRankingCycleCounter++
	if (e.netFlowRankingCycleCounter-1)%cycleCount != 0 {
		if e.cachedNetFlowRankingData != nil {
			logger.Infof("📋 NetFlowRanking cycle %d/%d: using cached data", e.netFlowRankingCycleCounter, cycleCount)
			return e.cachedNetFlowRankingData
		}
	}

	data := e.FetchNetFlowRankingData()
	if data == nil {
		if e.cachedNetFlowRankingData != nil {
			logger.Infof("⚠️ NetFlowRanking fetch failed, using cached data")
			return e.cachedNetFlowRankingData
		}
		return nil
	}

	e.cachedNetFlowRankingData = data
	logger.Infof("📋 NetFlowRanking cycle %d/%d: fetched and cached", e.netFlowRankingCycleCounter, cycleCount)
	return data
}

// FetchPriceRankingDataWithCycle wraps FetchPriceRankingData with cycle-based caching.
// Default cycleCount = 2 (cheapest endpoint, faster-moving data).
func (e *StrategyEngine) FetchPriceRankingDataWithCycle(cycleCount int) *nofxos.PriceRankingData {
	if cycleCount <= 0 {
		cycleCount = 2
	}
	if cycleCount == 1 {
		return e.FetchPriceRankingData()
	}

	e.priceRankingCycleMutex.Lock()
	defer e.priceRankingCycleMutex.Unlock()

	e.priceRankingCycleCounter++
	if (e.priceRankingCycleCounter-1)%cycleCount != 0 {
		if e.cachedPriceRankingData != nil {
			logger.Infof("📋 PriceRanking cycle %d/%d: using cached data", e.priceRankingCycleCounter, cycleCount)
			return e.cachedPriceRankingData
		}
	}

	data := e.FetchPriceRankingData()
	if data == nil {
		if e.cachedPriceRankingData != nil {
			logger.Infof("⚠️ PriceRanking fetch failed, using cached data")
			return e.cachedPriceRankingData
		}
		return nil
	}

	e.cachedPriceRankingData = data
	logger.Infof("📋 PriceRanking cycle %d/%d: fetched and cached", e.priceRankingCycleCounter, cycleCount)
	return data
}

// ============================================================================
// Helper Functions
// ============================================================================

// detectLanguage detects language from text content
// Returns LangChinese if text contains Chinese characters, otherwise LangEnglish
func detectLanguage(text string) Language {
	for _, r := range text {
		if r >= 0x4E00 && r <= 0x9FFF {
			return LangChinese
		}
	}
	return LangEnglish
}
