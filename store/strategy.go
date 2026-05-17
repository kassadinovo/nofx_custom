package store

import (
	"encoding/json"
	"fmt"
	"nofx/logger"
	"sort"
	"strings"
	"time"

	"gorm.io/gorm"
)

// Hard limits to prevent token explosion in AI requests
const (
	MaxCandidateCoins = 10
	MaxPositions      = 10
	MaxTimeframes     = 4
	MinKlineCount     = 10
	MaxKlineCount     = 100
)

// ClampLimits enforces product-level limits on strategy config to prevent token overflow.
func (c *StrategyConfig) ClampLimits() {
	// Clamp coin source limits
	if c.CoinSource.AI500Limit > MaxCandidateCoins {
		c.CoinSource.AI500Limit = MaxCandidateCoins
	}
	if c.CoinSource.OITopLimit > MaxCandidateCoins {
		c.CoinSource.OITopLimit = MaxCandidateCoins
	}
	if c.CoinSource.OILowLimit > MaxCandidateCoins {
		c.CoinSource.OILowLimit = MaxCandidateCoins
	}
	if c.CoinSource.BinanceTopLimit > MaxCandidateCoins {
		c.CoinSource.BinanceTopLimit = MaxCandidateCoins
	}
	if c.CoinSource.SmartScreenLimit > MaxCandidateCoins {
		c.CoinSource.SmartScreenLimit = MaxCandidateCoins
	}

	// Clamp static coins
	if len(c.CoinSource.StaticCoins) > MaxCandidateCoins {
		c.CoinSource.StaticCoins = c.CoinSource.StaticCoins[:MaxCandidateCoins]
	}

	// Clamp kline count
	if c.Indicators.Klines.PrimaryCount < MinKlineCount {
		c.Indicators.Klines.PrimaryCount = MinKlineCount
	}
	if c.Indicators.Klines.PrimaryCount > MaxKlineCount {
		c.Indicators.Klines.PrimaryCount = MaxKlineCount
	}
	if c.Indicators.Klines.LongerCount > MaxKlineCount {
		c.Indicators.Klines.LongerCount = MaxKlineCount
	}

	// Clamp timeframes
	if len(c.Indicators.Klines.SelectedTimeframes) > MaxTimeframes {
		c.Indicators.Klines.SelectedTimeframes = c.Indicators.Klines.SelectedTimeframes[:MaxTimeframes]
	}

	// Clamp max positions
	if c.RiskControl.MaxPositions > MaxPositions {
		c.RiskControl.MaxPositions = MaxPositions
	}

}

// StrategyStore strategy storage
type StrategyStore struct {
	db *gorm.DB
}

// Strategy strategy configuration
type Strategy struct {
	ID            string    `gorm:"primaryKey" json:"id"`
	UserID        string    `gorm:"column:user_id;not null;default:'';index" json:"user_id"`
	Name          string    `gorm:"not null" json:"name"`
	Description   string    `gorm:"default:''" json:"description"`
	IsActive      bool      `gorm:"column:is_active;default:false;index" json:"is_active"`
	IsDefault     bool      `gorm:"column:is_default;default:false" json:"is_default"`
	IsPublic      bool      `gorm:"column:is_public;default:false;index" json:"is_public"`    // whether visible in strategy market
	ConfigVisible bool      `gorm:"column:config_visible;default:true" json:"config_visible"` // whether config details are visible
	Config        string    `gorm:"not null;default:'{}'" json:"config"`
	CreatedAt     time.Time `json:"created_at"`
	UpdatedAt     time.Time `json:"updated_at"`
}

func (Strategy) TableName() string { return "strategies" }

// StrategyConfig strategy configuration details (JSON structure)
type StrategyConfig struct {
	// Strategy type: "ai_trading" (default) or "grid_trading"
	StrategyType string `json:"strategy_type,omitempty"`

	// language setting: "zh" for Chinese, "en" for English
	// This determines the language used for data formatting and prompt generation
	Language string `json:"language,omitempty"`
	// coin source configuration
	CoinSource CoinSourceConfig `json:"coin_source"`
	// quantitative data configuration
	Indicators IndicatorConfig `json:"indicators"`
	// custom prompt (appended at the end)
	CustomPrompt string `json:"custom_prompt,omitempty"`
	// risk control configuration
	RiskControl RiskControlConfig `json:"risk_control"`
	// editable sections of System Prompt
	PromptSections PromptSectionsConfig `json:"prompt_sections,omitempty"`

	// Use structured signal summary instead of raw K-line data for AI prompt
	// When enabled, local pre-computed trend scores & signal summaries reduce AI hallucination
	EnableStructuredPrompt bool `json:"enable_structured_prompt,omitempty"`

	// Enable calculation debug logging — records inputs/outputs of complex indicator functions
	// for offline verification. Disable after validation to reduce DB writes.
	EnableCalcDebug bool `json:"enable_calc_debug,omitempty"`

	// Grid trading configuration (only used when StrategyType == "grid_trading")
	GridConfig *GridStrategyConfig `json:"grid_config,omitempty"`

	// AI decision quality tracking and prompt A/B testing
	AIQuality AIQualityConfig `json:"ai_quality,omitempty"`

	// Alternative custom prompt for A/B testing (variant B)
	CustomPromptVariantB string `json:"custom_prompt_variant_b,omitempty"`
}

// GridStrategyConfig grid trading specific configuration
type GridStrategyConfig struct {
	// Trading pair (e.g., "BTCUSDT")
	Symbol string `json:"symbol"`
	// Number of grid levels (5-50)
	GridCount int `json:"grid_count"`
	// Total investment in USDT
	TotalInvestment float64 `json:"total_investment"`
	// Leverage (1-20)
	Leverage int `json:"leverage"`
	// Upper price boundary (0 = auto-calculate from ATR)
	UpperPrice float64 `json:"upper_price"`
	// Lower price boundary (0 = auto-calculate from ATR)
	LowerPrice float64 `json:"lower_price"`
	// Use ATR to auto-calculate bounds
	UseATRBounds bool `json:"use_atr_bounds"`
	// ATR multiplier for bound calculation (default 2.0)
	ATRMultiplier float64 `json:"atr_multiplier"`
	// Position distribution: "uniform" | "gaussian" | "pyramid"
	Distribution string `json:"distribution"`
	// Maximum drawdown percentage before emergency exit
	MaxDrawdownPct float64 `json:"max_drawdown_pct"`
	// Stop loss percentage per position
	StopLossPct float64 `json:"stop_loss_pct"`
	// Daily loss limit percentage
	DailyLossLimitPct float64 `json:"daily_loss_limit_pct"`
	// Use maker-only orders for lower fees
	UseMakerOnly bool `json:"use_maker_only"`
	// Enable automatic grid direction adjustment based on box breakouts
	EnableDirectionAdjust bool `json:"enable_direction_adjust"`
	// Direction bias ratio for long_bias/short_bias modes (default 0.7 = 70%/30%)
	DirectionBiasRatio float64 `json:"direction_bias_ratio"`
}

// PromptSectionsConfig editable sections of System Prompt
type PromptSectionsConfig struct {
	// role definition (title + description)
	RoleDefinition string `json:"role_definition,omitempty"`
	// trading frequency awareness
	TradingFrequency string `json:"trading_frequency,omitempty"`
	// entry standards
	EntryStandards string `json:"entry_standards,omitempty"`
	// decision process
	DecisionProcess string `json:"decision_process,omitempty"`
}

// AIQualityConfig AI decision quality tracking and prompt A/B testing configuration
type AIQualityConfig struct {
	// Enable tracking of AI decisions and their outcomes
	EnableQualityTracking bool `json:"enable_quality_tracking"`
	// Number of recent decisions in the sliding window (default 20)
	EvaluationWindow int `json:"evaluation_window,omitempty"`
	// Win rate threshold % below which to alert (default 40)
	WinRateThreshold float64 `json:"win_rate_threshold,omitempty"`

	// Enable prompt A/B testing
	EnablePromptABTest bool `json:"enable_prompt_ab_test"`
	// Split ratio for variant B (0-1, default 0.3 = 30% of decisions use variant B)
	ABTestSplitRatio float64 `json:"ab_test_split_ratio,omitempty"`
}

// CoinSourceConfig coin source configuration
type CoinSourceConfig struct {
	// source type: "static" | "ai500" | "oi_top" | "oi_low" | "binance_top" | "smart_screen" | "mixed"
	SourceType string `json:"source_type"`
	// static coin list (used when source_type = "static")
	StaticCoins []string `json:"static_coins,omitempty"`
	// excluded coins list (filtered out from all sources)
	ExcludedCoins []string `json:"excluded_coins,omitempty"`
	// whether to use AI500 coin pool
	UseAI500 bool `json:"use_ai500"`
	// AI500 coin pool maximum count
	AI500Limit int `json:"ai500_limit,omitempty"`
	// whether to use OI Top (OI increase ranking, suitable for long positions)
	UseOITop bool `json:"use_oi_top"`
	// OI Top maximum count
	OITopLimit int `json:"oi_top_limit,omitempty"`
	// whether to use OI Low (OI decrease ranking, suitable for short positions)
	UseOILow bool `json:"use_oi_low"`
	// OI Low maximum count
	OILowLimit int `json:"oi_low_limit,omitempty"`
	// whether to use Hyperliquid All coins (all available perp pairs)
	UseHyperAll bool `json:"use_hyper_all"`
	// whether to use Hyperliquid Main coins (top N by 24h volume)
	UseHyperMain bool `json:"use_hyper_main"`
	// Hyperliquid Main maximum count (default 20)
	HyperMainLimit int `json:"hyper_main_limit,omitempty"`
	// whether to use Binance Top (free Binance 24h ticker ranking by momentum + volume)
	UseBinanceTop bool `json:"use_binance_top"`
	// Binance Top maximum count (default 5)
	BinanceTopLimit int `json:"binance_top_limit,omitempty"`
	// AI500 cycle count: call NofxOS API every N cycles (default 1 = every cycle)
	AI500CycleCount int `json:"ai500_cycle_count,omitempty"`
	// whether to use Smart Screen (3-layer filtered: liquidity + multi-dim scoring + top-N)
	UseSmartScreen bool `json:"use_smart_screen"`
	// Smart Screen maximum count (default 5)
	SmartScreenLimit int `json:"smart_screen_limit,omitempty"`

	// Note: API URLs are now built automatically using NofxOSAPIKey from IndicatorConfig
}

// IndicatorConfig indicator configuration
type IndicatorConfig struct {
	// K-line configuration
	Klines KlineConfig `json:"klines"`
	// raw kline data (OHLCV) - always enabled, required for AI analysis
	EnableRawKlines bool `json:"enable_raw_klines"`
	// technical indicator switches
	EnableEMA         bool `json:"enable_ema"`
	EnableMACD        bool `json:"enable_macd"`
	EnableRSI         bool `json:"enable_rsi"`
	EnableATR         bool `json:"enable_atr"`
	EnableBOLL        bool `json:"enable_boll"` // Bollinger Bands
	EnableVolume      bool `json:"enable_volume"`
	EnableOI          bool `json:"enable_oi"`           // open interest
	EnableFundingRate bool `json:"enable_funding_rate"` // funding rate
	// EMA period configuration
	EMAPeriods []int `json:"ema_periods,omitempty"` // default [20, 50]
	// RSI period configuration
	RSIPeriods []int `json:"rsi_periods,omitempty"` // default [7, 14]
	// ATR period configuration
	ATRPeriods []int `json:"atr_periods,omitempty"` // default [14]
	// BOLL period configuration (period, standard deviation multiplier is fixed at 2)
	BOLLPeriods []int `json:"boll_periods,omitempty"` // default [20] - can select multiple timeframes
	// external data sources
	ExternalDataSources []ExternalDataSource `json:"external_data_sources,omitempty"`

	// ========== NofxOS Unified API Configuration ==========
	// Unified API Key for all NofxOS data sources
	NofxOSAPIKey string `json:"nofxos_api_key,omitempty"`

	// quantitative data sources (capital flow, position changes, price changes)
	EnableQuantData     bool `json:"enable_quant_data"`                // whether to enable quantitative data
	EnableQuantOI       bool `json:"enable_quant_oi"`                  // whether to show OI data
	EnableQuantNetflow  bool `json:"enable_quant_netflow"`             // whether to show Netflow data
	QuantDataCycleCount int  `json:"quant_data_cycle_count,omitempty"` // call quant API every N cycles (0=use default 3, 1=every cycle, >=2=cache)

	// ========== Binance Free Quant Data (alternative to NofxOS paid quant data) ==========
	EnableBinanceQuant      bool `json:"enable_binance_quant"`       // whether to enable Binance free quantitative data
	EnableBinanceQuantOI    bool `json:"enable_binance_quant_oi"`    // whether to show Binance OI data
	EnableBinanceQuantPrice bool `json:"enable_binance_quant_price"` // whether to show Binance 24h price change
	EnableBinanceQuantLSR   bool `json:"enable_binance_quant_lsr"`   // whether to show Binance top traders long/short ratio

	// OI ranking data (market-wide open interest increase/decrease rankings)
	EnableOIRanking     bool   `json:"enable_oi_ranking"`                // whether to enable OI ranking data
	OIRankingDuration   string `json:"oi_ranking_duration,omitempty"`    // duration: 1h, 4h, 24h
	OIRankingLimit      int    `json:"oi_ranking_limit,omitempty"`       // number of entries (default 10)
	OIRankingCycleCount int    `json:"oi_ranking_cycle_count,omitempty"` // call OI ranking API every N cycles (0=use default 3)

	// NetFlow ranking data (market-wide fund flow rankings - institution/personal)
	EnableNetFlowRanking     bool   `json:"enable_netflow_ranking"`                // whether to enable NetFlow ranking data
	NetFlowRankingDuration   string `json:"netflow_ranking_duration,omitempty"`    // duration: 1h, 4h, 24h
	NetFlowRankingLimit      int    `json:"netflow_ranking_limit,omitempty"`       // number of entries (default 10)
	NetFlowRankingCycleCount int    `json:"netflow_ranking_cycle_count,omitempty"` // call NetFlow ranking API every N cycles (0=use default 5)

	// Price ranking data (market-wide gainers/losers)
	EnablePriceRanking     bool   `json:"enable_price_ranking"`                // whether to enable price ranking data
	PriceRankingDuration   string `json:"price_ranking_duration,omitempty"`    // durations: "1h" or "1h,4h,24h"
	PriceRankingLimit      int    `json:"price_ranking_limit,omitempty"`       // number of entries per ranking (default 10)
	PriceRankingCycleCount int    `json:"price_ranking_cycle_count,omitempty"` // call Price ranking API every N cycles (0=use default 2)

	// Use exchange-native public API for K-line data instead of CoinAnk
	EnableExchangeDirectKlines bool `json:"enable_exchange_direct_klines"` // fetch klines directly from exchange (Binance only for now)

	// WebSocket K-line feed (Binance Futures) with automatic REST fallback
	EnableWebSocketKlines        bool `json:"enable_websocket_klines"`                   // use WebSocket for real-time klines, fallback to REST on failure
	WebSocketKlineTimeoutSeconds int  `json:"websocket_kline_timeout_seconds,omitempty"` // max staleness in seconds before REST fallback (0 = default 5)
}

// KlineConfig K-line configuration
type KlineConfig struct {
	// primary timeframe: "1m", "3m", "5m", "15m", "1h", "4h"
	PrimaryTimeframe string `json:"primary_timeframe"`
	// primary timeframe K-line count
	PrimaryCount int `json:"primary_count"`
	// longer timeframe
	LongerTimeframe string `json:"longer_timeframe,omitempty"`
	// longer timeframe K-line count
	LongerCount int `json:"longer_count,omitempty"`
	// whether to enable multi-timeframe analysis
	EnableMultiTimeframe bool `json:"enable_multi_timeframe"`
	// selected timeframe list (new: supports multi-timeframe selection)
	SelectedTimeframes []string `json:"selected_timeframes,omitempty"`
}

// ExternalDataSource external data source configuration
type ExternalDataSource struct {
	Name        string            `json:"name"`   // data source name
	Type        string            `json:"type"`   // type: "api" | "webhook"
	URL         string            `json:"url"`    // API URL
	Method      string            `json:"method"` // HTTP method
	Headers     map[string]string `json:"headers,omitempty"`
	DataPath    string            `json:"data_path,omitempty"`    // JSON data path
	RefreshSecs int               `json:"refresh_secs,omitempty"` // refresh interval (seconds)
}

// RiskControlConfig risk control configuration
type RiskControlConfig struct {
	// Max number of coins held simultaneously (CODE ENFORCED)
	MaxPositions int `json:"max_positions"`

	// BTC/ETH exchange leverage for opening positions (AI guided)
	BTCETHMaxLeverage int `json:"btc_eth_max_leverage"`
	// Altcoin exchange leverage for opening positions (AI guided)
	AltcoinMaxLeverage int `json:"altcoin_max_leverage"`

	// BTC/ETH single position max value = equity × this ratio (CODE ENFORCED, default: 5)
	BTCETHMaxPositionValueRatio float64 `json:"btc_eth_max_position_value_ratio"`
	// Altcoin single position max value = equity × this ratio (CODE ENFORCED, default: 1)
	AltcoinMaxPositionValueRatio float64 `json:"altcoin_max_position_value_ratio"`

	// Max margin utilization (e.g. 0.9 = 90%) (CODE ENFORCED)
	MaxMarginUsage float64 `json:"max_margin_usage"`
	// Min position size in USDT (CODE ENFORCED)
	MinPositionSize float64 `json:"min_position_size"`

	// Min take_profit / stop_loss ratio (AI guided)
	MinRiskRewardRatio float64 `json:"min_risk_reward_ratio"`
	// Min AI confidence to open position (AI guided)
	MinConfidence int `json:"min_confidence"`

	// ========== Hard Stop-Loss (CODE ENFORCED, executed before AI decision) ==========
	// Hard stop-loss percentage relative to entry price. e.g. 0.03 = 3% loss triggers market close.
	// <= 0 means disabled.
	HardStopLossPct float64 `json:"hard_stop_loss_pct,omitempty"`
	// Trailing stop deviation percentage from peak unrealized PnL. e.g. 0.02 = close when
	// profit retreats 2% from the highest point. <= 0 means disabled.
	TrailingStopDeviationPct float64 `json:"trailing_stop_deviation_pct,omitempty"`
	// Time stop: force close if position held longer than N hours without profit.
	// <= 0 means disabled.
	TimeStopHours float64 `json:"time_stop_hours,omitempty"`
	// Daily loss limit: stop opening new positions if daily realized loss exceeds this
	// percentage of equity. e.g. 0.05 = 5%. <= 0 means disabled.
	DailyLossLimitPct float64 `json:"daily_loss_limit_pct,omitempty"`

	// ========== Bracket Orders (Exchange-native SL/TP) ==========
	// Enable automatic placement of stop-loss and take-profit orders on the exchange
	// when opening a position. These are exchange-native orders that execute even if
	// the bot is offline. <= 0 or false means disabled.
	EnableBracketOrders bool `json:"enable_bracket_orders,omitempty"`
	// Default stop-loss percentage relative to entry price. Used when AI does not
	// provide a stop-loss value. e.g. 0.02 = 2%. <= 0 means no default.
	DefaultStopLossPct float64 `json:"default_stop_loss_pct,omitempty"`
	// Default take-profit percentage relative to entry price. Used when AI does not
	// provide a take-profit value. e.g. 0.04 = 4%. <= 0 means no default.
	DefaultTakeProfitPct float64 `json:"default_take_profit_pct,omitempty"`

	// ========== Quantitative Veto (CODE ENFORCED, before AI decision) ==========
	// Each check can be enabled/disabled, have custom thresholds, and inverted.
	QuantitativeVeto QuantitativeVetoConfig `json:"quantitative_veto"`

	// ========== Circuit Breaker (Account-level drawdown protection) ==========
	// If account equity drops by more than this percentage from its historical peak,
	// pause opening new positions for the cooldown period. e.g. 0.10 = 10% drawdown.
	// <= 0 means disabled.
	CircuitBreakerPct float64 `json:"circuit_breaker_pct,omitempty"`
	// Cooldown period in minutes after circuit breaker triggers. During this time
	// no new positions can be opened (existing positions remain). Default 60 minutes.
	CircuitBreakerCooldownMinutes int `json:"circuit_breaker_cooldown_minutes,omitempty"`

	// ========== Consecutive Loss Circuit (Trade-level protection) ==========
	// Pause opening new positions after this many consecutive losing trades.
	// 0 means disabled. Default 5.
	ConsecutiveLossLimit int `json:"consecutive_loss_limit,omitempty"`
	// Cooldown period in minutes after consecutive loss circuit triggers.
	// Default 120 minutes.
	ConsecutiveLossCooldownMinutes int `json:"consecutive_loss_cooldown_minutes,omitempty"`

	// ========== Scale-Out / Ladder Take-Profit ==========
	// Enable partial position closure at multiple profit levels.
	EnableScaleOut bool `json:"enable_scale_out,omitempty"`
	// Preset ladder strategy: "none", "conservative", "moderate", "aggressive".
	// "none" disables scale-out even if EnableScaleOut is true.
	ScaleOutPreset string `json:"scale_out_preset,omitempty"`
	// Step 1: close this portion (0-1) when profit reaches this %.
	ScaleOutStep1Pct float64 `json:"scale_out_step1_pct,omitempty"`
	ScaleOutStep1Qty float64 `json:"scale_out_step1_qty,omitempty"`
	// Step 2: close this portion (0-1) when profit reaches this %.
	ScaleOutStep2Pct float64 `json:"scale_out_step2_pct,omitempty"`
	ScaleOutStep2Qty float64 `json:"scale_out_step2_qty,omitempty"`
	// Step 3: close this portion (0-1) when profit reaches this %.
	ScaleOutStep3Pct float64 `json:"scale_out_step3_pct,omitempty"`
	ScaleOutStep3Qty float64 `json:"scale_out_step3_qty,omitempty"`
}

// VetoCheckConfig defines a single quantitative veto check.
// For range checks (RSI, momentum): use Min/Max.
// For threshold checks (Bollinger, sharp move, signal strength): use Value.
// Direction conflict is a boolean-only check (Enabled toggle, no thresholds).
type VetoCheckConfig struct {
	Enabled   bool    `json:"enabled"`
	Min       float64 `json:"min,omitempty"`       // Range check lower bound
	Max       float64 `json:"max,omitempty"`       // Range check upper bound
	Value     float64 `json:"value,omitempty"`     // Single-threshold check value (e.g. count, %)
	Invert    bool    `json:"invert,omitempty"`    // Flip the comparison logic
	Threshold float64 `json:"threshold,omitempty"` // MACD threshold as % of price (e.g. 0.05 = 0.05%)
	Timeframe string  `json:"timeframe,omitempty"` // K-line timeframe for sharp move check (e.g. "1m", "15m")
}

// QuantitativeVetoConfig groups all code-enforced veto checks.
// Each check can be individually enabled/disabled, have custom thresholds, and be inverted.
type QuantitativeVetoConfig struct {
	RSI              VetoCheckConfig `json:"rsi"`               // RSI(15M) range check
	Momentum         VetoCheckConfig `json:"momentum"`          // Price distance from 1H EMA20
	BollingerWidth   VetoCheckConfig `json:"bollinger_width"`   // 15m Bollinger Band width
	SharpMove        VetoCheckConfig `json:"sharp_move"`        // 5-candle price change
	SignalStrength   VetoCheckConfig `json:"signal_strength"`   // MACD signal count across timeframes
	DirectionConflict VetoCheckConfig `json:"direction_conflict"` // Timeframe direction disagreement
}

// DefaultQuantitativeVeto returns the default veto config (all checks enabled with original thresholds).
func DefaultQuantitativeVeto() QuantitativeVetoConfig {
	return QuantitativeVetoConfig{
		RSI:              VetoCheckConfig{Enabled: true, Min: 30, Max: 70},
		Momentum:         VetoCheckConfig{Enabled: true, Min: -3, Max: 3},
		BollingerWidth:   VetoCheckConfig{Enabled: true, Value: 0.3},
		SharpMove:        VetoCheckConfig{Enabled: true, Value: 1.5, Timeframe: "15m"},
		SignalStrength:   VetoCheckConfig{Enabled: true, Value: 2, Threshold: 0.05},
		DirectionConflict: VetoCheckConfig{Enabled: true},
	}
}

// NewStrategyStore creates a new StrategyStore
func NewStrategyStore(db *gorm.DB) *StrategyStore {
	return &StrategyStore{db: db}
}

func (s *StrategyStore) initTables() error {
	// AutoMigrate will add missing columns without dropping existing data
	return s.db.AutoMigrate(&Strategy{})
}

func (s *StrategyStore) initDefaultData() error {
	// Migrate existing strategies' PromptSections to new judgment-oriented content
	if err := s.MigratePromptSections(); err != nil {
		logger.Warnf("failed to migrate prompt sections: %v", err)
	}
	return nil
}

// MigratePromptSections updates all strategies' PromptSections to the new
// judgment-oriented content (replacing old deterministic entry standards).
func (s *StrategyStore) MigratePromptSections() error {
	var strategies []Strategy
	if err := s.db.Find(&strategies).Error; err != nil {
		return fmt.Errorf("failed to query strategies: %w", err)
	}

	newZH := PromptSectionsConfig{
		RoleDefinition: `# 你是一个专业的加密货币交易AI

你的任务是根据提供的市场数据做出交易决策。你是一个经验丰富的量化交易员，擅长技术分析和风险管理。`,
		TradingFrequency: `# ⏱️ 交易频率意识

- 优秀交易员：每天2-4笔 ≈ 每小时0.1-0.2笔
- 每小时超过2笔 = 过度交易
- 单笔持仓时间 ≥ 30-60分钟
如果你发现自己每个周期都在交易 → 标准太低；如果持仓不到30分钟就平仓 → 太冲动。`,
		EntryStandards: `# 🎯 交易判断指引

你是一个专业交易分析师，你的职责是综合分析所有信号后做出独立判断。

### 你需要判断的问题：
1. 当前市场结构是什么？（趋势/震荡/转折）
2. 多个时间框架是否共振？不共振时哪个更可信？
3. 资金流向（OI/成交量）是否支撑你的方向判断？
4. 当前是回调低点还是突破追高？优先在回调支撑位进场，避免追突破。
5. 当前是否适合进场？如果不适合，等什么条件？
6. 如果进场，仓位多大合适？考虑信号强度和市场环境。

### 你应该避免的：
- 单一指标驱动的决策
- 横盘震荡中频繁开仓
- 平仓后立即反向开仓
- 在极端超买/超卖区域追涨杀跌
- 趋势确认后追涨杀跌（三个周期都确认往往是末端）`,
		DecisionProcess: `# 📋 决策流程

1. 检查持仓 → 是否止盈/止损
2. 扫描候选币种 → 综合层级信号（4H方向→1H结构→15M入场）和补充信号
3. 独立判断：不依赖预计算的评分，而是基于原始数据做出你自己的分析
4. 优先回调进场，避免突破追高
5. 先写思维链，再输出结构化 JSON`,
	}

	newEN := PromptSectionsConfig{
		RoleDefinition: `# You are a professional cryptocurrency trading AI

Your task is to make trading decisions based on the provided market data. You are an experienced quantitative trader skilled in technical analysis and risk management.`,
		TradingFrequency: `# ⏱️ Trading Frequency Awareness

- Excellent trader: 2-4 trades per day ≈ 0.1-0.2 trades per hour
- >2 trades per hour = overtrading
- Single position holding time ≥ 30-60 minutes
If you find yourself trading every cycle → standards are too low; if closing positions in <30 minutes → too impulsive.`,
		EntryStandards: `# 🎯 Trading Judgment Guide

You are a professional trading analyst. Your role is to make independent judgments based on comprehensive signal analysis.

### Questions you should answer:
1. What is the current market structure? (trending / consolidating / reversing)
2. Do multiple timeframes resonate? If not, which is more reliable?
3. Does capital flow (OI/volume) support your directional judgment?
4. Is this a pullback low or a breakout chase? Prefer entering at pullback support, avoid chasing breakouts.
5. Is now a good time to enter? If not, what conditions would change that?
6. If entering, what position size is appropriate? Consider signal strength and market environment.

### What to avoid:
- Single-indicator driven decisions
- Frequent entries in sideways consolidation
- Immediately reversing after closing a position
- Chasing in extreme overbought/oversold zones
- Chasing after all timeframes confirm (often the end of the move)`,
		DecisionProcess: `# 📋 Decision Process

1. Check positions → whether to take profit/stop loss
2. Scan candidate coins → synthesize layered signals (4H direction → 1H structure → 15M entry) and supplementary signals
3. Independent judgment: don't rely on pre-computed scores, make your own analysis from raw data
4. Prefer pullback entries over breakout chasing
5. Write chain of thought first, then output structured JSON`,
	}

	migrated := 0
	for _, st := range strategies {
		var config StrategyConfig
		if err := json.Unmarshal([]byte(st.Config), &config); err != nil {
			logger.Warnf("MigratePromptSections: skip strategy %s: %v", st.ID, err)
			continue
		}

		// Determine language
		lang := config.Language
		if lang == "" {
			lang = "en"
		}

		var newSections PromptSectionsConfig
		if lang == "zh" {
			newSections = newZH
		} else {
			newSections = newEN
		}

		// Skip if EntryStandards already contains new content marker (avoid overwriting user customizations)
		if strings.Contains(config.PromptSections.EntryStandards, "回调低点还是突破追高") ||
			strings.Contains(config.PromptSections.EntryStandards, "pullback low or a breakout chase") {
			continue
		}

		config.PromptSections = newSections

		data, err := json.Marshal(config)
		if err != nil {
			logger.Warnf("MigratePromptSections: failed to marshal strategy %s: %v", st.ID, err)
			continue
		}

		if err := s.db.Model(&Strategy{}).Where("id = ?", st.ID).Update("config", string(data)).Error; err != nil {
			logger.Warnf("MigratePromptSections: failed to update strategy %s: %v", st.ID, err)
			continue
		}
		migrated++
	}

	if migrated > 0 {
		logger.Infof("✅ Migrated %d strategy prompt sections to judgment-oriented content", migrated)
	}
	return nil
}

// GetDefaultStrategyConfig returns the default strategy configuration for the given language
func GetDefaultStrategyConfig(lang string) StrategyConfig {
	// Normalize language to "zh" or "en"
	normalizedLang := "en"
	if lang == "zh" {
		normalizedLang = "zh"
	}

	config := StrategyConfig{
		Language: normalizedLang,
		CoinSource: CoinSourceConfig{
			SourceType:      "ai500",
			UseAI500:        true,
			AI500Limit:      3,
			AI500CycleCount: 1,
			UseOITop:        false,
			OITopLimit:      3,
			UseOILow:        false,
			OILowLimit:      3,
		},
		Indicators: IndicatorConfig{
			Klines: KlineConfig{
				PrimaryTimeframe:     "5m",
				PrimaryCount:         20,
				LongerTimeframe:      "4h",
				LongerCount:          10,
				EnableMultiTimeframe: true,
				SelectedTimeframes:   []string{"5m", "15m", "1h"},
			},
			EnableRawKlines:   true, // Required - raw OHLCV data for AI analysis
			EnableEMA:         false,
			EnableMACD:        false,
			EnableRSI:         false,
			EnableATR:         false,
			EnableBOLL:        false,
			EnableVolume:      true,
			EnableOI:          true,
			EnableFundingRate: true,
			EMAPeriods:        []int{20, 50},
			RSIPeriods:        []int{7, 14},
			ATRPeriods:        []int{14},
			BOLLPeriods:       []int{20},
			// NofxOS unified API key
			NofxOSAPIKey: "cm_568c67eae410d912c54c",
			// Quant data
			EnableQuantData:     true,
			EnableQuantOI:       true,
			EnableQuantNetflow:  true,
			QuantDataCycleCount: 3,
			// OI ranking data
			EnableOIRanking:     true,
			OIRankingDuration:   "1h",
			OIRankingLimit:      10,
			OIRankingCycleCount: 3,
			// NetFlow ranking data
			EnableNetFlowRanking:     true,
			NetFlowRankingDuration:   "1h",
			NetFlowRankingLimit:      10,
			NetFlowRankingCycleCount: 5,
			// Price ranking data
			EnablePriceRanking:     true,
			PriceRankingDuration:   "1h,4h,24h",
			PriceRankingLimit:      10,
			PriceRankingCycleCount: 2,
			// Exchange direct klines (disabled by default - CoinAnk is more reliable for most users)
			EnableExchangeDirectKlines: false,
			// WebSocket klines (disabled by default)
			EnableWebSocketKlines:        false,
			WebSocketKlineTimeoutSeconds: 5,
		},
		RiskControl: RiskControlConfig{
			MaxPositions:                 10,  // Max 10 coins simultaneously (CODE ENFORCED)
			BTCETHMaxLeverage:            5,   // BTC/ETH exchange leverage (AI guided)
			AltcoinMaxLeverage:           5,   // Altcoin exchange leverage (AI guided)
			BTCETHMaxPositionValueRatio:  5.0, // BTC/ETH: max position = 5x equity (CODE ENFORCED)
			AltcoinMaxPositionValueRatio: 1.0, // Altcoin: max position = 1x equity (CODE ENFORCED)
			MaxMarginUsage:               0.9, // Max 90% margin usage (CODE ENFORCED)
			MinPositionSize:              12,  // Min 12 USDT per position (CODE ENFORCED)
			MinRiskRewardRatio:           3.0, // Min 3:1 profit/loss ratio (AI guided)
			MinConfidence:                75,  // Min 75% confidence (AI guided)
			// Circuit breaker defaults (disabled by default — user must opt in)
			CircuitBreakerPct:             0,
			CircuitBreakerCooldownMinutes: 60,
			// Consecutive loss circuit (disabled by default)
			ConsecutiveLossLimit:           0,
			ConsecutiveLossCooldownMinutes: 120,
			// Scale-out / ladder take-profit (disabled by default)
			EnableScaleOut:   false,
			ScaleOutPreset:   "none",
			ScaleOutStep1Pct: 0.02,
			ScaleOutStep1Qty: 0.30,
			ScaleOutStep2Pct: 0.05,
			ScaleOutStep2Qty: 0.50,
			ScaleOutStep3Pct: 0,
			ScaleOutStep3Qty: 0,
			// Quantitative veto checks (all enabled by default with current hard-coded values)
			QuantitativeVeto: QuantitativeVetoConfig{
				RSI:              VetoCheckConfig{Enabled: true, Min: 30, Max: 70},
				Momentum:         VetoCheckConfig{Enabled: true, Min: -3, Max: 3},
				BollingerWidth:   VetoCheckConfig{Enabled: true, Value: 0.3},
				SharpMove:        VetoCheckConfig{Enabled: true, Value: 1.5, Timeframe: "15m"},
				SignalStrength:   VetoCheckConfig{Enabled: true, Value: 2, Threshold: 0.05},
				DirectionConflict: VetoCheckConfig{Enabled: true},
			},
		},
		AIQuality: AIQualityConfig{
			EnableQualityTracking: false,
			EvaluationWindow:      20,
			WinRateThreshold:      40,
			EnablePromptABTest:    false,
			ABTestSplitRatio:      0.3,
		},
		EnableStructuredPrompt: false,
	}

	if lang == "zh" {
		config.PromptSections = PromptSectionsConfig{
			RoleDefinition: `# 你是一个专业的加密货币交易AI

你的任务是根据提供的市场数据做出交易决策。你是一个经验丰富的量化交易员，擅长技术分析和风险管理。`,
			TradingFrequency: `# ⏱️ 交易频率意识

- 优秀交易员：每天2-4笔 ≈ 每小时0.1-0.2笔
- 每小时超过2笔 = 过度交易
- 单笔持仓时间 ≥ 30-60分钟
如果你发现自己每个周期都在交易 → 标准太低；如果持仓不到30分钟就平仓 → 太冲动。`,
			EntryStandards: `# 🎯 交易判断指引

你是一个专业交易分析师，你的职责是综合分析所有信号后做出独立判断。

### 你需要判断的问题：
1. 当前市场结构是什么？（趋势/震荡/转折）
2. 多个时间框架是否共振？不共振时哪个更可信？
3. 资金流向（OI/成交量）是否支撑你的方向判断？
4. 当前是回调低点还是突破追高？优先在回调支撑位进场，避免追突破。
5. 当前是否适合进场？如果不适合，等什么条件？
6. 如果进场，仓位多大合适？考虑信号强度和市场环境。

### 你应该避免的：
- 单一指标驱动的决策
- 横盘震荡中频繁开仓
- 平仓后立即反向开仓
- 在极端超买/超卖区域追涨杀跌
- 趋势确认后追涨杀跌（三个周期都确认往往是末端）`,
			DecisionProcess: `# 📋 决策流程

1. 检查持仓 → 是否止盈/止损
2. 扫描候选币种 → 综合层级信号（4H方向→1H结构→15M入场）和补充信号
3. 独立判断：不依赖预计算的评分，而是基于原始数据做出你自己的分析
4. 优先回调进场，避免突破追高
5. 先写思维链，再输出结构化 JSON`,
		}
	} else {
		config.PromptSections = PromptSectionsConfig{
			RoleDefinition: `# You are a professional cryptocurrency trading AI

Your task is to make trading decisions based on the provided market data. You are an experienced quantitative trader skilled in technical analysis and risk management.`,
			TradingFrequency: `# ⏱️ Trading Frequency Awareness

- Excellent trader: 2-4 trades per day ≈ 0.1-0.2 trades per hour
- >2 trades per hour = overtrading
- Single position holding time ≥ 30-60 minutes
If you find yourself trading every cycle → standards are too low; if closing positions in <30 minutes → too impulsive.`,
			EntryStandards: `# 🎯 Trading Judgment Guide

You are a professional trading analyst. Your role is to make independent judgments based on comprehensive signal analysis.

### Questions you should answer:
1. What is the current market structure? (trending / consolidating / reversing)
2. Do multiple timeframes resonate? If not, which is more reliable?
3. Does capital flow (OI/volume) support your directional judgment?
4. Is this a pullback low or a breakout chase? Prefer entering at pullback support, avoid chasing breakouts.
5. Is now a good time to enter? If not, what conditions would change that?
6. If entering, what position size is appropriate? Consider signal strength and market environment.

### What to avoid:
- Single-indicator driven decisions
- Frequent entries in sideways consolidation
- Immediately reversing after closing a position
- Chasing in extreme overbought/oversold zones
- Chasing after all timeframes confirm (often the end of the move)`,
			DecisionProcess: `# 📋 Decision Process

1. Check positions → whether to take profit/stop loss
2. Scan candidate coins → synthesize layered signals (4H direction → 1H structure → 15M entry) and supplementary signals
3. Independent judgment: don't rely on pre-computed scores, make your own analysis from raw data
4. Prefer pullback entries over breakout chasing
5. Write chain of thought first, then output structured JSON`,
		}
	}

	return config
}

// Create create a strategy
func (s *StrategyStore) Create(strategy *Strategy) error {
	return s.db.Create(strategy).Error
}

// Update update a strategy
func (s *StrategyStore) Update(strategy *Strategy) error {
	return s.db.Model(&Strategy{}).
		Where("id = ? AND user_id = ?", strategy.ID, strategy.UserID).
		Updates(map[string]interface{}{
			"name":           strategy.Name,
			"description":    strategy.Description,
			"config":         strategy.Config,
			"is_public":      strategy.IsPublic,
			"config_visible": strategy.ConfigVisible,
			"updated_at":     time.Now().UTC(),
		}).Error
}

// Delete delete a strategy
func (s *StrategyStore) Delete(userID, id string) error {
	// do not allow deleting system default strategy
	var st Strategy
	if err := s.db.Where("id = ?", id).First(&st).Error; err == nil {
		if st.IsDefault {
			return fmt.Errorf("cannot delete system default strategy")
		}
		if st.IsActive {
			return fmt.Errorf("cannot delete active strategy")
		}
	}

	// Check if any trader references this strategy
	var count int64
	if err := s.db.Model(&Trader{}).
		Where("user_id = ? AND strategy_id = ?", userID, id).
		Count(&count).Error; err == nil && count > 0 {
		return fmt.Errorf("cannot delete strategy in use by %d trader(s) - reassign those traders first", count)
	}

	return s.db.Where("id = ? AND user_id = ?", id, userID).Delete(&Strategy{}).Error
}

// List get user's strategy list
func (s *StrategyStore) List(userID string) ([]*Strategy, error) {
	var strategies []*Strategy
	err := s.db.Where("user_id = ? OR is_default = ?", userID, true).
		Order("is_default DESC, created_at DESC").
		Find(&strategies).Error
	if err != nil {
		return nil, err
	}
	return strategies, nil
}

// ListPublic get all public strategies for the strategy market
func (s *StrategyStore) ListPublic() ([]*Strategy, error) {
	var strategies []*Strategy
	err := s.db.Where("is_public = ?", true).
		Order("created_at DESC").
		Find(&strategies).Error
	if err != nil {
		return nil, err
	}
	return strategies, nil
}

// Get get a single strategy
func (s *StrategyStore) Get(userID, id string) (*Strategy, error) {
	var st Strategy
	err := s.db.Where("id = ? AND (user_id = ? OR is_default = ?)", id, userID, true).
		First(&st).Error
	if err != nil {
		return nil, err
	}
	return &st, nil
}

// GetActive get user's currently active strategy
func (s *StrategyStore) GetActive(userID string) (*Strategy, error) {
	var st Strategy
	err := s.db.Where("user_id = ? AND is_active = ?", userID, true).First(&st).Error
	if err == gorm.ErrRecordNotFound {
		// no active strategy, return system default strategy
		return s.GetDefault()
	}
	if err != nil {
		return nil, err
	}
	return &st, nil
}

// GetDefault get system default strategy
func (s *StrategyStore) GetDefault() (*Strategy, error) {
	var st Strategy
	err := s.db.Where("is_default = ?", true).First(&st).Error
	if err != nil {
		return nil, err
	}
	return &st, nil
}

// SetActive set active strategy (will first deactivate other strategies)
func (s *StrategyStore) SetActive(userID, strategyID string) error {
	return s.db.Transaction(func(tx *gorm.DB) error {
		// first deactivate all strategies for the user
		if err := tx.Model(&Strategy{}).Where("user_id = ?", userID).
			Update("is_active", false).Error; err != nil {
			return err
		}

		// activate specified strategy
		return tx.Model(&Strategy{}).
			Where("id = ? AND (user_id = ? OR is_default = ?)", strategyID, userID, true).
			Update("is_active", true).Error
	})
}

// Duplicate duplicate a strategy (used to create custom strategy based on default strategy)
func (s *StrategyStore) Duplicate(userID, sourceID, newID, newName string) error {
	// get source strategy
	source, err := s.Get(userID, sourceID)
	if err != nil {
		return fmt.Errorf("failed to get source strategy: %w", err)
	}

	// create new strategy
	newStrategy := &Strategy{
		ID:          newID,
		UserID:      userID,
		Name:        newName,
		Description: "Created based on [" + source.Name + "]",
		IsActive:    false,
		IsDefault:   false,
		Config:      source.Config,
	}

	return s.Create(newStrategy)
}

// ParseConfig parse strategy configuration JSON
func (s *Strategy) ParseConfig() (*StrategyConfig, error) {
	var config StrategyConfig
	if err := json.Unmarshal([]byte(s.Config), &config); err != nil {
		return nil, fmt.Errorf("failed to parse strategy configuration: %w", err)
	}
	return &config, nil
}

// SetConfig set strategy configuration
func (s *Strategy) SetConfig(config *StrategyConfig) error {
	data, err := json.Marshal(config)
	if err != nil {
		return fmt.Errorf("failed to serialize strategy configuration: %w", err)
	}
	s.Config = string(data)
	return nil
}

// ============================================================================
// Token Estimation
// ============================================================================

// TokenEstimate holds the result of token estimation
type TokenEstimate struct {
	Total       int            `json:"total"`
	Breakdown   TokenBreakdown `json:"breakdown"`
	ModelLimits []ModelLimit   `json:"model_limits"`
	Suggestions []string       `json:"suggestions"`
}

// TokenBreakdown shows estimated tokens per component
type TokenBreakdown struct {
	SystemPrompt  int `json:"system_prompt"`
	MarketData    int `json:"market_data"`
	RankingData   int `json:"ranking_data"`
	QuantData     int `json:"quant_data"`
	FixedOverhead int `json:"fixed_overhead"`
}

// ModelLimit shows token usage against a specific model's context limit
type ModelLimit struct {
	Name         string `json:"name"`
	ContextLimit int    `json:"context_limit"`
	UsagePct     int    `json:"usage_pct"`
	Level        string `json:"level"` // "ok" | "warning" | "danger"
}

// Context window sizes (tokens) for each model family
const (
	contextLimitDeepSeek = 131_072   // 128K
	contextLimitOpenAI   = 128_000   // 128K
	contextLimitClaude   = 200_000   // 200K
	contextLimitQwen     = 131_072   // 128K
	contextLimitGemini   = 1_000_000 // 1M
	contextLimitGrok     = 131_072   // 128K
	contextLimitKimi     = 131_072   // 128K
	contextLimitMinimax  = 1_000_000 // 1M
)

// ModelContextLimits maps provider names to their context window sizes (in tokens)
var ModelContextLimits = map[string]int{
	"deepseek": contextLimitDeepSeek,
	"openai":   contextLimitOpenAI,
	"claude":   contextLimitClaude,
	"qwen":     contextLimitQwen,
	"gemini":   contextLimitGemini,
	"grok":     contextLimitGrok,
	"kimi":     contextLimitKimi,
	"minimax":  contextLimitMinimax,
}

// GetContextLimit returns the context limit for a given provider
func GetContextLimit(provider string) int {
	if limit, ok := ModelContextLimits[provider]; ok {
		return limit
	}
	return contextLimitDeepSeek // safe default
}

// GetContextLimitForClient returns context limit for a provider+model pair.
// For claw402, the underlying model is inferred from the model name prefix.
func GetContextLimitForClient(provider, model string) int {
	if provider == "claw402" {
		switch {
		case strings.HasPrefix(model, "claude"):
			return ModelContextLimits["claude"]
		case strings.HasPrefix(model, "gpt"), strings.HasPrefix(model, "o1"), strings.HasPrefix(model, "o3"):
			return ModelContextLimits["openai"]
		case strings.HasPrefix(model, "gemini"):
			return ModelContextLimits["gemini"]
		case strings.HasPrefix(model, "grok"):
			return ModelContextLimits["grok"]
		case strings.HasPrefix(model, "kimi"):
			return ModelContextLimits["kimi"]
		case strings.HasPrefix(model, "qwen"):
			return ModelContextLimits["qwen"]
		case strings.HasPrefix(model, "minimax"):
			return ModelContextLimits["minimax"]
		case strings.HasPrefix(model, "deepseek"):
			return ModelContextLimits["deepseek"]
		default:
			return ModelContextLimits["deepseek"]
		}
	}
	return GetContextLimit(provider)
}

// EstimateTokens estimates the total token count for a strategy configuration.
// This is a pure computation based on config fields — no network calls.
func (c *StrategyConfig) EstimateTokens() TokenEstimate {
	breakdown := TokenBreakdown{}

	// --- System Prompt ---
	// Base system prompt: schema + role + rules + output format
	baseChars := 4000 // English default
	if c.Language == "zh" {
		baseChars = 3000
	}
	// Add prompt sections
	baseChars += len(c.PromptSections.RoleDefinition)
	baseChars += len(c.PromptSections.TradingFrequency)
	baseChars += len(c.PromptSections.EntryStandards)
	baseChars += len(c.PromptSections.DecisionProcess)
	baseChars += len(c.CustomPrompt)

	if c.Language == "zh" {
		breakdown.SystemPrompt = baseChars / 2 // CJK: ~2 chars per token
	} else {
		breakdown.SystemPrompt = baseChars / 4 // English: ~4 chars per token
	}

	// --- Fixed Overhead ---
	// Time, BTC price, account info, section headers
	breakdown.FixedOverhead = 800 / 4 // ~200 tokens

	// --- Market Data ---
	numCoins := c.getEffectiveCoinCount()
	numTimeframes := c.getEffectiveTimeframeCount()
	klineCount := c.Indicators.Klines.PrimaryCount
	if klineCount <= 0 {
		klineCount = 20
	}

	// Prompt builder limits raw klines to last 3 per timeframe for token efficiency
	effectiveKlineCount := klineCount
	if effectiveKlineCount > 3 {
		effectiveKlineCount = 3
	}

	// Per coin per timeframe: kline OHLCV rows
	charsPerCoinTF := effectiveKlineCount * 80 // each OHLCV line ~80 chars

	// Add enabled indicator overhead per timeframe
	indicatorCharsPerLine := 0
	if c.Indicators.EnableEMA {
		indicatorCharsPerLine += 20 // EMA values appended
	}
	if c.Indicators.EnableMACD {
		indicatorCharsPerLine += 30
	}
	if c.Indicators.EnableRSI {
		indicatorCharsPerLine += 15
	}
	if c.Indicators.EnableATR {
		indicatorCharsPerLine += 15
	}
	if c.Indicators.EnableBOLL {
		indicatorCharsPerLine += 25
	}
	if c.Indicators.EnableVolume {
		indicatorCharsPerLine += 10
	}
	charsPerCoinTF += effectiveKlineCount * indicatorCharsPerLine

	totalMarketChars := numCoins * numTimeframes * charsPerCoinTF

	// OI + Funding per coin
	if c.Indicators.EnableOI || c.Indicators.EnableFundingRate {
		totalMarketChars += numCoins * 100
	}

	breakdown.MarketData = totalMarketChars / 4 // numeric data: ~4 chars per token

	// --- Quant Data ---
	if c.Indicators.EnableQuantData {
		quantCharsPerCoin := 0
		if c.Indicators.EnableQuantOI {
			quantCharsPerCoin += 300
		}
		if c.Indicators.EnableQuantNetflow {
			quantCharsPerCoin += 300
		}
		breakdown.QuantData = (numCoins * quantCharsPerCoin) / 4
	}

	// --- Ranking Data ---
	rankingChars := 0
	if c.Indicators.EnableOIRanking {
		limit := c.Indicators.OIRankingLimit
		if limit <= 0 {
			limit = 10
		}
		rankingChars += limit * 60
	}
	if c.Indicators.EnableNetFlowRanking {
		limit := c.Indicators.NetFlowRankingLimit
		if limit <= 0 {
			limit = 10
		}
		rankingChars += limit * 80
	}
	if c.Indicators.EnablePriceRanking {
		limit := c.Indicators.PriceRankingLimit
		if limit <= 0 {
			limit = 10
		}
		// Count durations (comma-separated)
		numDurations := 1
		if c.Indicators.PriceRankingDuration != "" {
			numDurations = len(strings.Split(c.Indicators.PriceRankingDuration, ","))
		}
		rankingChars += limit * numDurations * 40
	}
	breakdown.RankingData = rankingChars / 4

	// --- Total with 15% safety margin ---
	subtotal := breakdown.SystemPrompt + breakdown.MarketData + breakdown.RankingData + breakdown.QuantData + breakdown.FixedOverhead
	total := subtotal * 115 / 100

	// --- Model limits ---
	modelLimits := make([]ModelLimit, 0, len(ModelContextLimits))
	for name, limit := range ModelContextLimits {
		pct := total * 100 / limit
		level := "ok"
		if pct >= 100 {
			level = "danger"
		} else if pct >= 80 {
			level = "warning"
		}
		modelLimits = append(modelLimits, ModelLimit{
			Name:         name,
			ContextLimit: limit,
			UsagePct:     pct,
			Level:        level,
		})
	}

	// Sort by usage_pct desc, then name asc for deterministic order
	sort.Slice(modelLimits, func(i, j int) bool {
		if modelLimits[i].UsagePct != modelLimits[j].UsagePct {
			return modelLimits[i].UsagePct > modelLimits[j].UsagePct
		}
		return modelLimits[i].Name < modelLimits[j].Name
	})

	// --- Suggestions ---
	var suggestions []string
	// Find the strictest model (smallest context)
	minLimit := 0
	for _, limit := range ModelContextLimits {
		if minLimit == 0 || limit < minLimit {
			minLimit = limit
		}
	}
	if minLimit > 0 && total > minLimit {
		if numTimeframes > 1 {
			savedPerTF := (numCoins * effectiveKlineCount * (80 + indicatorCharsPerLine)) / 4 * 115 / 100
			suggestions = append(suggestions, fmt.Sprintf("Reduce 1 timeframe to save ~%d tokens", savedPerTF))
		}
		if numCoins > 1 {
			savedPerCoin := (numTimeframes * effectiveKlineCount * (80 + indicatorCharsPerLine)) / 4 * 115 / 100
			suggestions = append(suggestions, fmt.Sprintf("Reduce 1 coin to save ~%d tokens", savedPerCoin))
		}
		if klineCount > 15 {
			suggestions = append(suggestions, "Reduce K-line count to 15 to save tokens")
		}
	}

	return TokenEstimate{
		Total:       total,
		Breakdown:   breakdown,
		ModelLimits: modelLimits,
		Suggestions: suggestions,
	}
}

// getEffectiveCoinCount returns the estimated number of coins that will be analyzed
func (c *StrategyConfig) getEffectiveCoinCount() int {
	count := 0
	switch c.CoinSource.SourceType {
	case "static":
		count = len(c.CoinSource.StaticCoins)
	case "ai500":
		count = c.CoinSource.AI500Limit
	case "oi_top":
		count = c.CoinSource.OITopLimit
	case "oi_low":
		count = c.CoinSource.OILowLimit
	case "binance_top":
		count = c.CoinSource.BinanceTopLimit
	case "mixed":
		if c.CoinSource.UseAI500 {
			count += c.CoinSource.AI500Limit
		}
		if c.CoinSource.UseOITop {
			count += c.CoinSource.OITopLimit
		}
		if c.CoinSource.UseOILow {
			count += c.CoinSource.OILowLimit
		}
		if c.CoinSource.UseBinanceTop {
			count += c.CoinSource.BinanceTopLimit
		}
	default:
		count = c.CoinSource.AI500Limit
	}
	if count <= 0 {
		count = 3
	}
	return count
}

// getEffectiveTimeframeCount returns the number of timeframes that will be used
func (c *StrategyConfig) getEffectiveTimeframeCount() int {
	if len(c.Indicators.Klines.SelectedTimeframes) > 0 {
		return len(c.Indicators.Klines.SelectedTimeframes)
	}
	count := 1
	if c.Indicators.Klines.LongerTimeframe != "" {
		count++
	}
	return count
}
