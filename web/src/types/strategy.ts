// Strategy Studio Types
export interface Strategy {
  id: string
  name: string
  description: string
  is_active: boolean
  is_default: boolean
  is_public: boolean // 是否在策略市场公开
  config_visible: boolean // 配置参数是否公开可见
  config: StrategyConfig
  created_at: string
  updated_at: string
}

// 策略使用统计
export interface StrategyStats {
  clone_count: number // 被克隆次数
  active_users: number // 当前使用人数
  top_performers?: StrategyPerformer[] // 收益排行
}

// 策略使用者收益排行
export interface StrategyPerformer {
  user_id: string
  user_name: string // 脱敏后的用户名
  total_pnl_pct: number // 总收益率
  total_pnl: number // 总收益金额
  win_rate: number // 胜率
  trade_count: number // 交易次数
  using_since: string // 使用开始时间
  rank: number // 排名
}

export interface PromptSectionsConfig {
  role_definition?: string
  trading_frequency?: string
  entry_standards?: string
  decision_process?: string
}

export interface StrategyConfig {
  // Strategy type: "ai_trading" (default) or "grid_trading"
  strategy_type?: 'ai_trading' | 'grid_trading'
  // Language setting: "zh" for Chinese, "en" for English
  // Determines the language used for data formatting and prompt generation
  language?: 'zh' | 'en'
  coin_source: CoinSourceConfig
  indicators: IndicatorConfig
  custom_prompt?: string
  risk_control: RiskControlConfig
  prompt_sections?: PromptSectionsConfig
  // Grid trading configuration (only used when strategy_type is 'grid_trading')
  grid_config?: GridStrategyConfig | null
  // AI decision quality tracking and prompt A/B testing
  ai_quality?: AIQualityConfig
  // Alternative custom prompt for A/B testing (variant B)
  custom_prompt_variant_b?: string
  // Use structured signal summary instead of raw K-line data in prompts
  enable_structured_prompt?: boolean
}

// Grid trading specific configuration
export interface GridStrategyConfig {
  // Trading pair (e.g., "BTCUSDT")
  symbol: string
  // Number of grid levels (5-50)
  grid_count: number
  // Total investment in USDT
  total_investment: number
  // Leverage (1-20)
  leverage: number
  // Upper price boundary (0 = auto-calculate from ATR)
  upper_price: number
  // Lower price boundary (0 = auto-calculate from ATR)
  lower_price: number
  // Use ATR to auto-calculate bounds
  use_atr_bounds: boolean
  // ATR multiplier for bound calculation (default 2.0)
  atr_multiplier: number
  // Position distribution: "uniform" | "gaussian" | "pyramid"
  distribution: 'uniform' | 'gaussian' | 'pyramid'
  // Maximum drawdown percentage before emergency exit
  max_drawdown_pct: number
  // Stop loss percentage per position
  stop_loss_pct: number
  // Daily loss limit percentage
  daily_loss_limit_pct: number
  // Use maker-only orders for lower fees
  use_maker_only: boolean
  // Enable automatic grid direction adjustment based on box breakouts
  enable_direction_adjust?: boolean
  // Direction bias ratio for long_bias/short_bias modes (default 0.7 = 70%/30%)
  direction_bias_ratio?: number
}

export interface CoinSourceConfig {
  source_type:
    | 'static'
    | 'ai500'
    | 'oi_top'
    | 'oi_low'
    | 'binance_top'
    | 'smart_screen'
    | 'mixed'
  static_coins?: string[]
  excluded_coins?: string[] // 排除的币种列表
  use_ai500: boolean
  ai500_limit?: number
  ai500_cycle_count?: number
  use_oi_top: boolean
  oi_top_limit?: number
  use_oi_low: boolean
  oi_low_limit?: number
  use_binance_top?: boolean
  binance_top_limit?: number
  use_smart_screen?: boolean
  smart_screen_limit?: number
  // Note: API URLs are now built automatically using nofxos_api_key from IndicatorConfig
}

export interface IndicatorConfig {
  klines: KlineConfig
  // Raw OHLCV kline data - required for AI analysis
  enable_raw_klines: boolean
  // Technical indicators (optional)
  enable_ema: boolean
  enable_macd: boolean
  enable_rsi: boolean
  enable_atr: boolean
  enable_boll: boolean
  enable_volume: boolean
  enable_oi: boolean
  enable_funding_rate: boolean
  ema_periods?: number[]
  rsi_periods?: number[]
  atr_periods?: number[]
  boll_periods?: number[]
  external_data_sources?: ExternalDataSource[]

  // ========== NofxOS 数据源统一配置 ==========
  // Unified NofxOS API Key - used for all NofxOS data sources
  nofxos_api_key?: string

  // 量化数据源（资金流向、持仓变化、价格变化）
  enable_quant_data?: boolean
  enable_quant_oi?: boolean
  enable_quant_netflow?: boolean
  quant_data_cycle_count?: number

  // ========== Binance 免费量化数据 ==========
  enable_binance_quant?: boolean
  enable_binance_quant_oi?: boolean
  enable_binance_quant_price?: boolean
  enable_binance_quant_lsr?: boolean

  // OI 排行数据（市场持仓量增减排行）
  enable_oi_ranking?: boolean
  oi_ranking_duration?: string // "1h", "4h", "24h"
  oi_ranking_limit?: number
  oi_ranking_cycle_count?: number

  // NetFlow 排行数据（机构/散户资金流向排行）
  enable_netflow_ranking?: boolean
  netflow_ranking_duration?: string // "1h", "4h", "24h"
  netflow_ranking_limit?: number
  netflow_ranking_cycle_count?: number

  // Price 排行数据（涨跌幅排行）
  enable_price_ranking?: boolean
  price_ranking_duration?: string // "1h", "4h", "24h" or "1h,4h,24h"
  price_ranking_limit?: number
  price_ranking_cycle_count?: number

  // 交易所直连K线（绕过CoinAnk，直接从交易所公网API获取）
  enable_exchange_direct_klines?: boolean

  // WebSocket K线（Binance Futures实时推送，异常时自动回落REST）
  enable_websocket_klines?: boolean
  websocket_kline_timeout_seconds?: number // 回落等待秒数（0=默认5）
}

export interface KlineConfig {
  primary_timeframe: string
  primary_count: number
  longer_timeframe?: string
  longer_count?: number
  enable_multi_timeframe: boolean
  // 新增：支持选择多个时间周期
  selected_timeframes?: string[]
}

export interface ExternalDataSource {
  name: string
  type: 'api' | 'webhook'
  url: string
  method: string
  headers?: Record<string, string>
  data_path?: string
  refresh_secs?: number
}

export interface RiskControlConfig {
  // Max number of coins held simultaneously (CODE ENFORCED)
  max_positions: number

  // Trading Leverage - exchange leverage for opening positions (AI guided)
  btc_eth_max_leverage: number // BTC/ETH max exchange leverage
  altcoin_max_leverage: number // Altcoin max exchange leverage

  // Position Value Ratio - single position notional value / account equity (CODE ENFORCED)
  // Max position value = equity × this ratio
  btc_eth_max_position_value_ratio?: number // default: 5 (BTC/ETH max position = 5x equity)
  altcoin_max_position_value_ratio?: number // default: 1 (Altcoin max position = 1x equity)

  // Risk Parameters
  max_margin_usage: number // Max margin utilization, e.g. 0.9 = 90% (CODE ENFORCED)
  min_position_size: number // Min position size in USDT (CODE ENFORCED)
  min_risk_reward_ratio: number // Min take_profit / stop_loss ratio (AI guided)
  min_confidence: number // Min AI confidence to open position (AI guided)

  // Hard Stop-Loss (CODE ENFORCED, executed before AI decision each cycle)
  hard_stop_loss_pct?: number // e.g. 0.03 = close at 3% loss. <=0 = disabled
  trailing_stop_deviation_pct?: number // e.g. 0.02 = close when profit retreats 2% from peak. <=0 = disabled
  time_stop_hours?: number // force close after N hours without profit. <=0 = disabled
  daily_loss_limit_pct?: number // stop opening new positions if daily loss exceeds N% of equity. <=0 = disabled

  // Bracket Orders (Exchange-native SL/TP)
  enable_bracket_orders?: boolean // Place SL/TP on exchange when opening position
  default_stop_loss_pct?: number // Default SL % if AI doesn't provide one. <=0 = no default
  default_take_profit_pct?: number // Default TP % if AI doesn't provide one. <=0 = no default

  // Quantitative Veto (CODE ENFORCED, configurable per check)
  quantitative_veto?: QuantitativeVetoConfig

  // Circuit Breaker (Account-level drawdown protection)
  circuit_breaker_pct?: number // e.g. 0.10 = pause new positions at 10% drawdown from peak. <=0 = disabled
  circuit_breaker_cooldown_minutes?: number // Cooldown period after trigger. Default 60

  // Consecutive Loss Circuit (Trade-level protection)
  consecutive_loss_limit?: number // Pause after N consecutive losing trades. 0=disabled
  consecutive_loss_cooldown_minutes?: number // Cooldown after trigger. Default 120

  // Scale-Out / Ladder Take-Profit
  enable_scale_out?: boolean
  scale_out_preset?: 'none' | 'conservative' | 'moderate' | 'aggressive' | 'custom'
  scale_out_step1_pct?: number
  scale_out_step1_qty?: number
  scale_out_step2_pct?: number
  scale_out_step2_qty?: number
  scale_out_step3_pct?: number
  scale_out_step3_qty?: number
}

export interface VetoCheckConfig {
  enabled: boolean
  min?: number       // Range check lower bound
  max?: number       // Range check upper bound
  value?: number     // Single-threshold check value
  invert?: boolean
  threshold?: number // MACD threshold as % of price (e.g. 0.05 = 0.05%)
  timeframe?: string // K-line timeframe (e.g. "1m", "5m", "15m", "1h")
}

export interface QuantitativeVetoConfig {
  rsi: VetoCheckConfig
  momentum: VetoCheckConfig
  bollinger_width: VetoCheckConfig
  sharp_move: VetoCheckConfig
  signal_strength: VetoCheckConfig
  direction_conflict: VetoCheckConfig
}

// AI decision quality tracking and prompt A/B testing configuration
export interface AIQualityConfig {
  // Enable tracking of AI decisions and their outcomes
  enable_quality_tracking?: boolean
  // Number of recent decisions in the sliding window (default 20)
  evaluation_window?: number
  // Win rate threshold % below which to alert (default 40)
  win_rate_threshold?: number
  // Enable prompt A/B testing
  enable_prompt_ab_test?: boolean
  // Split ratio for variant B (0-1, default 0.3 = 30%)
  ab_test_split_ratio?: number
}
