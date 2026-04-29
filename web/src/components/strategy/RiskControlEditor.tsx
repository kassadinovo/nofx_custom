import { Shield, AlertTriangle, TrendingUp } from 'lucide-react'
import type { RiskControlConfig } from '../../types'
import { riskControl, ts } from '../../i18n/strategy-translations'
import { NofxSelect } from '../ui/select'

interface RiskControlEditorProps {
  config: RiskControlConfig
  onChange: (config: RiskControlConfig) => void
  disabled?: boolean
  language: string
}

export function RiskControlEditor({
  config,
  onChange,
  disabled,
  language,
}: RiskControlEditorProps) {
  const updateField = <K extends keyof RiskControlConfig>(
    key: K,
    value: RiskControlConfig[K]
  ) => {
    if (!disabled) {
      onChange({ ...config, [key]: value })
    }
  }

  return (
    <div className="space-y-6">
      {/* Position Limits */}
      <div>
        <div className="flex items-center gap-2 mb-4">
          <Shield className="w-5 h-5" style={{ color: '#F0B90B' }} />
          <h3 className="font-medium" style={{ color: '#EAECEF' }}>
            {ts(riskControl.positionLimits, language)}
          </h3>
        </div>

        <div className="grid grid-cols-1 gap-4 mb-4">
          <div
            className="p-4 rounded-lg"
            style={{ background: '#0B0E11', border: '1px solid #2B3139' }}
          >
            <label className="block text-sm mb-1" style={{ color: '#EAECEF' }}>
              {ts(riskControl.maxPositions, language)}
            </label>
            <p className="text-xs mb-2" style={{ color: '#848E9C' }}>
              {ts(riskControl.maxPositionsDesc, language)}
            </p>
            <input
              type="number"
              value={config.max_positions ?? 3}
              onChange={(e) =>
                updateField('max_positions', parseInt(e.target.value) || 3)
              }
              disabled={disabled}
              min={1}
              max={3}
              className="w-32 px-3 py-2 rounded"
              style={{
                background: '#1E2329',
                border: '1px solid #2B3139',
                color: '#EAECEF',
              }}
            />
          </div>
        </div>

        {/* Trading Leverage (Exchange) */}
        <div className="mb-2">
          <p className="text-xs font-medium mb-2" style={{ color: '#F0B90B' }}>
            {ts(riskControl.tradingLeverage, language)}
          </p>
        </div>
        <div className="grid grid-cols-2 gap-4 mb-4">
          <div
            className="p-4 rounded-lg"
            style={{ background: '#0B0E11', border: '1px solid #2B3139' }}
          >
            <label className="block text-sm mb-1" style={{ color: '#EAECEF' }}>
              {ts(riskControl.btcEthLeverage, language)}
            </label>
            <p className="text-xs mb-2" style={{ color: '#848E9C' }}>
              {ts(riskControl.btcEthLeverageDesc, language)}
            </p>
            <div className="flex items-center gap-2">
              <input
                type="range"
                value={config.btc_eth_max_leverage ?? 5}
                onChange={(e) =>
                  updateField('btc_eth_max_leverage', parseInt(e.target.value))
                }
                disabled={disabled}
                min={1}
                max={20}
                className="flex-1 accent-yellow-500"
              />
              <span
                className="w-12 text-center font-mono"
                style={{ color: '#F0B90B' }}
              >
                {config.btc_eth_max_leverage ?? 5}x
              </span>
            </div>
          </div>

          <div
            className="p-4 rounded-lg"
            style={{ background: '#0B0E11', border: '1px solid #2B3139' }}
          >
            <label className="block text-sm mb-1" style={{ color: '#EAECEF' }}>
              {ts(riskControl.altcoinLeverage, language)}
            </label>
            <p className="text-xs mb-2" style={{ color: '#848E9C' }}>
              {ts(riskControl.altcoinLeverageDesc, language)}
            </p>
            <div className="flex items-center gap-2">
              <input
                type="range"
                value={config.altcoin_max_leverage ?? 5}
                onChange={(e) =>
                  updateField('altcoin_max_leverage', parseInt(e.target.value))
                }
                disabled={disabled}
                min={1}
                max={20}
                className="flex-1 accent-yellow-500"
              />
              <span
                className="w-12 text-center font-mono"
                style={{ color: '#F0B90B' }}
              >
                {config.altcoin_max_leverage ?? 5}x
              </span>
            </div>
          </div>
        </div>

        {/* Position Value Ratio (Risk Control - CODE ENFORCED) */}
        <div className="mb-2">
          <p className="text-xs font-medium" style={{ color: '#0ECB81' }}>
            {ts(riskControl.positionValueRatio, language)}
          </p>
          <p className="text-xs mt-1" style={{ color: '#848E9C' }}>
            {ts(riskControl.positionValueRatioDesc, language)}
          </p>
        </div>
        <div className="grid grid-cols-2 gap-4">
          <div
            className="p-4 rounded-lg"
            style={{ background: '#0B0E11', border: '1px solid #0ECB81' }}
          >
            <label className="block text-sm mb-1" style={{ color: '#EAECEF' }}>
              {ts(riskControl.btcEthPositionValueRatio, language)}
            </label>
            <p className="text-xs mb-2" style={{ color: '#848E9C' }}>
              {ts(riskControl.btcEthPositionValueRatioDesc, language)}
            </p>
            <div className="flex items-center gap-2">
              <input
                type="range"
                value={config.btc_eth_max_position_value_ratio ?? 5}
                onChange={(e) =>
                  updateField(
                    'btc_eth_max_position_value_ratio',
                    parseFloat(e.target.value)
                  )
                }
                disabled={disabled}
                min={0.5}
                max={10}
                step={0.5}
                className="flex-1 accent-green-500"
              />
              <span
                className="w-12 text-center font-mono"
                style={{ color: '#0ECB81' }}
              >
                {config.btc_eth_max_position_value_ratio ?? 5}x
              </span>
            </div>
          </div>

          <div
            className="p-4 rounded-lg"
            style={{ background: '#0B0E11', border: '1px solid #0ECB81' }}
          >
            <label className="block text-sm mb-1" style={{ color: '#EAECEF' }}>
              {ts(riskControl.altcoinPositionValueRatio, language)}
            </label>
            <p className="text-xs mb-2" style={{ color: '#848E9C' }}>
              {ts(riskControl.altcoinPositionValueRatioDesc, language)}
            </p>
            <div className="flex items-center gap-2">
              <input
                type="range"
                value={config.altcoin_max_position_value_ratio ?? 1}
                onChange={(e) =>
                  updateField(
                    'altcoin_max_position_value_ratio',
                    parseFloat(e.target.value)
                  )
                }
                disabled={disabled}
                min={0.5}
                max={10}
                step={0.5}
                className="flex-1 accent-green-500"
              />
              <span
                className="w-12 text-center font-mono"
                style={{ color: '#0ECB81' }}
              >
                {config.altcoin_max_position_value_ratio ?? 1}x
              </span>
            </div>
          </div>
        </div>
      </div>

      {/* Risk Parameters */}
      <div>
        <div className="flex items-center gap-2 mb-4">
          <AlertTriangle className="w-5 h-5" style={{ color: '#F6465D' }} />
          <h3 className="font-medium" style={{ color: '#EAECEF' }}>
            {ts(riskControl.riskParameters, language)}
          </h3>
        </div>

        <div className="grid grid-cols-2 gap-4">
          <div
            className="p-4 rounded-lg"
            style={{ background: '#0B0E11', border: '1px solid #2B3139' }}
          >
            <label className="block text-sm mb-1" style={{ color: '#EAECEF' }}>
              {ts(riskControl.minRiskReward, language)}
            </label>
            <p className="text-xs mb-2" style={{ color: '#848E9C' }}>
              {ts(riskControl.minRiskRewardDesc, language)}
            </p>
            <div className="flex items-center">
              <span style={{ color: '#848E9C' }}>1:</span>
              <input
                type="number"
                value={config.min_risk_reward_ratio ?? 3}
                onChange={(e) =>
                  updateField(
                    'min_risk_reward_ratio',
                    parseFloat(e.target.value) || 3
                  )
                }
                disabled={disabled}
                min={1}
                max={10}
                step={0.5}
                className="w-20 px-3 py-2 rounded ml-2"
                style={{
                  background: '#1E2329',
                  border: '1px solid #2B3139',
                  color: '#EAECEF',
                }}
              />
            </div>
          </div>

          <div
            className="p-4 rounded-lg"
            style={{ background: '#0B0E11', border: '1px solid #0ECB81' }}
          >
            <label className="block text-sm mb-1" style={{ color: '#EAECEF' }}>
              {ts(riskControl.maxMarginUsage, language)}
            </label>
            <p className="text-xs mb-2" style={{ color: '#848E9C' }}>
              {ts(riskControl.maxMarginUsageDesc, language)}
            </p>
            <div className="flex items-center gap-2">
              <input
                type="range"
                value={(config.max_margin_usage ?? 0.9) * 100}
                onChange={(e) =>
                  updateField(
                    'max_margin_usage',
                    parseInt(e.target.value) / 100
                  )
                }
                disabled={disabled}
                min={10}
                max={100}
                className="flex-1 accent-green-500"
              />
              <span
                className="w-12 text-center font-mono"
                style={{ color: '#0ECB81' }}
              >
                {Math.round((config.max_margin_usage ?? 0.9) * 100)}%
              </span>
            </div>
          </div>
        </div>
      </div>

      {/* Entry Requirements */}
      <div>
        <div className="flex items-center gap-2 mb-4">
          <Shield className="w-5 h-5" style={{ color: '#0ECB81' }} />
          <h3 className="font-medium" style={{ color: '#EAECEF' }}>
            {ts(riskControl.entryRequirements, language)}
          </h3>
        </div>

        <div className="grid grid-cols-2 gap-4">
          <div
            className="p-4 rounded-lg"
            style={{ background: '#0B0E11', border: '1px solid #2B3139' }}
          >
            <label className="block text-sm mb-1" style={{ color: '#EAECEF' }}>
              {ts(riskControl.minPositionSize, language)}
            </label>
            <p className="text-xs mb-2" style={{ color: '#848E9C' }}>
              {ts(riskControl.minPositionSizeDesc, language)}
            </p>
            <div className="flex items-center">
              <input
                type="number"
                value={config.min_position_size ?? 12}
                onChange={(e) =>
                  updateField(
                    'min_position_size',
                    parseFloat(e.target.value) || 12
                  )
                }
                disabled={disabled}
                min={10}
                max={1000}
                className="w-24 px-3 py-2 rounded"
                style={{
                  background: '#1E2329',
                  border: '1px solid #2B3139',
                  color: '#EAECEF',
                }}
              />
              <span className="ml-2" style={{ color: '#848E9C' }}>
                USDT
              </span>
            </div>
          </div>

          <div
            className="p-4 rounded-lg"
            style={{ background: '#0B0E11', border: '1px solid #2B3139' }}
          >
            <label className="block text-sm mb-1" style={{ color: '#EAECEF' }}>
              {ts(riskControl.minConfidence, language)}
            </label>
            <p className="text-xs mb-2" style={{ color: '#848E9C' }}>
              {ts(riskControl.minConfidenceDesc, language)}
            </p>
            <div className="flex items-center gap-2">
              <input
                type="range"
                value={config.min_confidence ?? 75}
                onChange={(e) =>
                  updateField('min_confidence', parseInt(e.target.value))
                }
                disabled={disabled}
                min={50}
                max={100}
                className="flex-1 accent-green-500"
              />
              <span
                className="w-12 text-center font-mono"
                style={{ color: '#0ECB81' }}
              >
                {config.min_confidence ?? 75}
              </span>
            </div>
          </div>
        </div>
      </div>

      {/* Hard Stop-Loss */}
      <div>
        <div className="flex items-center gap-2 mb-4">
          <AlertTriangle className="w-5 h-5" style={{ color: '#F6465D' }} />
          <h3 className="font-medium" style={{ color: '#EAECEF' }}>
            {ts(riskControl.hardStops, language)}
          </h3>
        </div>

        <div className="grid grid-cols-2 gap-4">
          <div
            className="p-4 rounded-lg"
            style={{ background: '#0B0E11', border: '1px solid #F6465D' }}
          >
            <label className="block text-sm mb-1" style={{ color: '#EAECEF' }}>
              {ts(riskControl.hardStopLoss, language)}
            </label>
            <p className="text-xs mb-2" style={{ color: '#848E9C' }}>
              {ts(riskControl.hardStopLossDesc, language)}
            </p>
            <div className="flex items-center gap-2">
              <input
                type="number"
                value={((config.hard_stop_loss_pct ?? 0) * 100).toFixed(1)}
                onChange={(e) =>
                  updateField(
                    'hard_stop_loss_pct',
                    parseFloat(e.target.value) / 100
                  )
                }
                disabled={disabled}
                min={0}
                max={50}
                step={0.5}
                className="w-20 px-3 py-2 rounded"
                style={{
                  background: '#1E2329',
                  border: '1px solid #2B3139',
                  color: '#EAECEF',
                }}
              />
              <span style={{ color: '#848E9C' }}>%</span>
            </div>
          </div>

          <div
            className="p-4 rounded-lg"
            style={{ background: '#0B0E11', border: '1px solid #F6465D' }}
          >
            <label className="block text-sm mb-1" style={{ color: '#EAECEF' }}>
              {ts(riskControl.trailingStop, language)}
            </label>
            <p className="text-xs mb-2" style={{ color: '#848E9C' }}>
              {ts(riskControl.trailingStopDesc, language)}
            </p>
            <div className="flex items-center gap-2">
              <input
                type="number"
                value={(
                  (config.trailing_stop_deviation_pct ?? 0) * 100
                ).toFixed(1)}
                onChange={(e) =>
                  updateField(
                    'trailing_stop_deviation_pct',
                    parseFloat(e.target.value) / 100
                  )
                }
                disabled={disabled}
                min={0}
                max={20}
                step={0.5}
                className="w-20 px-3 py-2 rounded"
                style={{
                  background: '#1E2329',
                  border: '1px solid #2B3139',
                  color: '#EAECEF',
                }}
              />
              <span style={{ color: '#848E9C' }}>%</span>
            </div>
          </div>

          <div
            className="p-4 rounded-lg"
            style={{ background: '#0B0E11', border: '1px solid #F6465D' }}
          >
            <label className="block text-sm mb-1" style={{ color: '#EAECEF' }}>
              {ts(riskControl.timeStop, language)}
            </label>
            <p className="text-xs mb-2" style={{ color: '#848E9C' }}>
              {ts(riskControl.timeStopDesc, language)}
            </p>
            <div className="flex items-center gap-2">
              <input
                type="number"
                value={config.time_stop_hours ?? 0}
                onChange={(e) =>
                  updateField('time_stop_hours', parseFloat(e.target.value))
                }
                disabled={disabled}
                min={0}
                max={72}
                step={0.5}
                className="w-20 px-3 py-2 rounded"
                style={{
                  background: '#1E2329',
                  border: '1px solid #2B3139',
                  color: '#EAECEF',
                }}
              />
              <span style={{ color: '#848E9C' }}>h</span>
            </div>
          </div>

          <div
            className="p-4 rounded-lg"
            style={{ background: '#0B0E11', border: '1px solid #F6465D' }}
          >
            <label className="block text-sm mb-1" style={{ color: '#EAECEF' }}>
              {ts(riskControl.dailyLossLimit, language)}
            </label>
            <p className="text-xs mb-2" style={{ color: '#848E9C' }}>
              {ts(riskControl.dailyLossLimitDesc, language)}
            </p>
            <div className="flex items-center gap-2">
              <input
                type="number"
                value={((config.daily_loss_limit_pct ?? 0) * 100).toFixed(1)}
                onChange={(e) =>
                  updateField(
                    'daily_loss_limit_pct',
                    parseFloat(e.target.value) / 100
                  )
                }
                disabled={disabled}
                min={0}
                max={50}
                step={0.5}
                className="w-20 px-3 py-2 rounded"
                style={{
                  background: '#1E2329',
                  border: '1px solid #2B3139',
                  color: '#EAECEF',
                }}
              />
              <span style={{ color: '#848E9C' }}>%</span>
            </div>
          </div>
        </div>
      </div>

      {/* Bracket Orders */}
      <div>
        <div className="flex items-center gap-2 mb-4">
          <Shield className="w-5 h-5" style={{ color: '#F0B90B' }} />
          <h3 className="font-medium" style={{ color: '#EAECEF' }}>
            {ts(riskControl.bracketOrders, language)}
          </h3>
        </div>

        <div className="p-4 rounded-lg mb-4" style={{ background: '#0B0E11', border: '1px solid #2B3139' }}>
          <div className="flex items-center gap-3 mb-2">
            <input
              type="checkbox"
              id="bracket-orders"
              checked={config.enable_bracket_orders ?? false}
              onChange={(e) =>
                updateField('enable_bracket_orders', e.target.checked)
              }
              disabled={disabled}
              className="w-4 h-4 accent-yellow-500"
            />
            <label htmlFor="bracket-orders" className="text-sm" style={{ color: '#EAECEF' }}>
              {ts(riskControl.enableBracketOrders, language)}
            </label>
          </div>
          <p className="text-xs" style={{ color: '#848E9C' }}>
            {ts(riskControl.bracketOrdersDesc, language)}
          </p>
        </div>

        {config.enable_bracket_orders && (
          <div className="grid grid-cols-2 gap-4">
            <div
              className="p-4 rounded-lg"
              style={{ background: '#0B0E11', border: '1px solid #F0B90B' }}
            >
              <label className="block text-sm mb-1" style={{ color: '#EAECEF' }}>
                {ts(riskControl.defaultStopLoss, language)}
              </label>
              <p className="text-xs mb-2" style={{ color: '#848E9C' }}>
                {ts(riskControl.defaultStopLossDesc, language)}
              </p>
              <div className="flex items-center gap-2">
                <input
                  type="number"
                  value={((config.default_stop_loss_pct ?? 0) * 100).toFixed(1)}
                  onChange={(e) =>
                    updateField(
                      'default_stop_loss_pct',
                      parseFloat(e.target.value) / 100
                    )
                  }
                  disabled={disabled}
                  min={0}
                  max={20}
                  step={0.5}
                  className="w-20 px-3 py-2 rounded"
                  style={{
                    background: '#1E2329',
                    border: '1px solid #2B3139',
                    color: '#EAECEF',
                  }}
                />
                <span style={{ color: '#848E9C' }}>%</span>
              </div>
            </div>

            <div
              className="p-4 rounded-lg"
              style={{ background: '#0B0E11', border: '1px solid #F0B90B' }}
            >
              <label className="block text-sm mb-1" style={{ color: '#EAECEF' }}>
                {ts(riskControl.defaultTakeProfit, language)}
              </label>
              <p className="text-xs mb-2" style={{ color: '#848E9C' }}>
                {ts(riskControl.defaultTakeProfitDesc, language)}
              </p>
              <div className="flex items-center gap-2">
                <input
                  type="number"
                  value={((config.default_take_profit_pct ?? 0) * 100).toFixed(1)}
                  onChange={(e) =>
                    updateField(
                      'default_take_profit_pct',
                      parseFloat(e.target.value) / 100
                    )
                  }
                  disabled={disabled}
                  min={0}
                  max={50}
                  step={0.5}
                  className="w-20 px-3 py-2 rounded"
                  style={{
                    background: '#1E2329',
                    border: '1px solid #2B3139',
                    color: '#EAECEF',
                  }}
                />
                <span style={{ color: '#848E9C' }}>%</span>
              </div>
            </div>
          </div>
        )}
      </div>

      {/* Circuit Breaker */}
      <div>
        <div className="flex items-center gap-2 mb-4">
          <AlertTriangle className="w-5 h-5" style={{ color: '#F6465D' }} />
          <h3 className="font-medium" style={{ color: '#EAECEF' }}>
            {ts(riskControl.circuitBreaker, language)}
          </h3>
        </div>

        <div className="grid grid-cols-2 gap-4">
          <div
            className="p-4 rounded-lg"
            style={{ background: '#0B0E11', border: '1px solid #2B3139' }}
          >
            <label className="block text-sm mb-1" style={{ color: '#EAECEF' }}>
              {ts(riskControl.circuitBreakerPct, language)}
            </label>
            <p className="text-xs mb-2" style={{ color: '#848E9C' }}>
              {ts(riskControl.circuitBreakerPctDesc, language)}
            </p>
            <div className="flex items-center gap-2">
              <input
                type="number"
                value={((config.circuit_breaker_pct ?? 0) * 100).toFixed(0)}
                onChange={(e) =>
                  updateField(
                    'circuit_breaker_pct',
                    parseFloat(e.target.value) / 100
                  )
                }
                disabled={disabled}
                min={0}
                max={50}
                step={1}
                className="w-20 px-3 py-2 rounded"
                style={{
                  background: '#1E2329',
                  border: '1px solid #2B3139',
                  color: '#EAECEF',
                }}
              />
              <span style={{ color: '#848E9C' }}>%</span>
            </div>
          </div>

          <div
            className="p-4 rounded-lg"
            style={{ background: '#0B0E11', border: '1px solid #2B3139' }}
          >
            <label className="block text-sm mb-1" style={{ color: '#EAECEF' }}>
              {ts(riskControl.circuitBreakerCooldown, language)}
            </label>
            <p className="text-xs mb-2" style={{ color: '#848E9C' }}>
              {ts(riskControl.circuitBreakerCooldownDesc, language)}
            </p>
            <div className="flex items-center gap-2">
              <input
                type="number"
                value={config.circuit_breaker_cooldown_minutes ?? 60}
                onChange={(e) =>
                  updateField(
                    'circuit_breaker_cooldown_minutes',
                    parseInt(e.target.value) || 60
                  )
                }
                disabled={disabled}
                min={5}
                max={1440}
                step={5}
                className="w-20 px-3 py-2 rounded"
                style={{
                  background: '#1E2329',
                  border: '1px solid #2B3139',
                  color: '#EAECEF',
                }}
              />
              <span style={{ color: '#848E9C' }}>min</span>
            </div>
          </div>
        </div>
      </div>

      {/* Consecutive Loss Circuit */}
      <div>
        <div className="flex items-center gap-2 mb-4">
          <AlertTriangle className="w-5 h-5" style={{ color: '#F6465D' }} />
          <h3 className="font-medium" style={{ color: '#EAECEF' }}>{ts(riskControl.consecutiveLossCircuit, language)}</h3>
        </div>
        <div className="grid grid-cols-2 gap-4">
          <div className="p-4 rounded-lg" style={{ background: '#0B0E11', border: '1px solid #2B3139' }}>
            <label className="block text-sm mb-1" style={{ color: '#EAECEF' }}>{ts(riskControl.consecutiveLossLimit, language)}</label>
            <p className="text-xs mb-2" style={{ color: '#848E9C' }}>{ts(riskControl.consecutiveLossLimitDesc, language)}</p>
            <NofxSelect
              value={config.consecutive_loss_limit ?? 0}
              onChange={(val) => !disabled && updateField('consecutive_loss_limit', parseInt(val) || 0)}
              disabled={disabled}
              className="w-24 px-2 py-1 rounded text-xs"
              style={{ background: '#1E2329', border: '1px solid #2B3139', color: '#EAECEF' }}
              options={[
                { value: 0, label: language === 'zh' ? '禁用' : 'Disabled' },
                { value: 3, label: '3' },
                { value: 5, label: '5' },
                { value: 10, label: '10' },
                { value: 15, label: '15' },
                { value: 20, label: '20' },
              ]}
            />
          </div>
          <div className="p-4 rounded-lg" style={{ background: '#0B0E11', border: '1px solid #2B3139' }}>
            <label className="block text-sm mb-1" style={{ color: '#EAECEF' }}>{ts(riskControl.consecutiveLossCooldown, language)}</label>
            <p className="text-xs mb-2" style={{ color: '#848E9C' }}>{ts(riskControl.consecutiveLossCooldownDesc, language)}</p>
            <NofxSelect
              value={config.consecutive_loss_cooldown_minutes ?? 120}
              onChange={(val) => !disabled && updateField('consecutive_loss_cooldown_minutes', parseInt(val) || 120)}
              disabled={disabled}
              className="w-24 px-2 py-1 rounded text-xs"
              style={{ background: '#1E2329', border: '1px solid #2B3139', color: '#EAECEF' }}
              options={[
                { value: 30, label: '30 min' },
                { value: 60, label: '60 min' },
                { value: 120, label: '120 min' },
                { value: 240, label: '240 min' },
                { value: 480, label: '480 min' },
              ]}
            />
          </div>
        </div>
      </div>

      {/* Scale-Out / Ladder TP */}
      <div>
        <div className="flex items-center gap-2 mb-4">
          <TrendingUp className="w-5 h-5" style={{ color: '#0ECB81' }} />
          <h3 className="font-medium" style={{ color: '#EAECEF' }}>{ts(riskControl.scaleOut, language)}</h3>
        </div>
        <div className="p-4 rounded-lg mb-4" style={{ background: '#0B0E11', border: '1px solid #2B3139' }}>
          <label className="block text-sm mb-1" style={{ color: '#EAECEF' }}>{ts(riskControl.scaleOutPreset, language)}</label>
          <p className="text-xs mb-2" style={{ color: '#848E9C' }}>{ts(riskControl.scaleOutPresetDesc, language)}</p>
          <NofxSelect
            value={config.scale_out_preset || 'none'}
            onChange={(val) => {
              if (disabled) return
              const preset = val as RiskControlConfig['scale_out_preset']
              const updates: Partial<RiskControlConfig> = { scale_out_preset: preset, enable_scale_out: preset !== 'none' }
              if (preset === 'conservative') {
                updates.scale_out_step1_pct = 0.02; updates.scale_out_step1_qty = 0.30
                updates.scale_out_step2_pct = 0.05; updates.scale_out_step2_qty = 0.50
                updates.scale_out_step3_pct = 0; updates.scale_out_step3_qty = 0
              } else if (preset === 'moderate') {
                updates.scale_out_step1_pct = 0.02; updates.scale_out_step1_qty = 0.25
                updates.scale_out_step2_pct = 0.05; updates.scale_out_step2_qty = 0.35
                updates.scale_out_step3_pct = 0.10; updates.scale_out_step3_qty = 0.25
              } else if (preset === 'aggressive') {
                updates.scale_out_step1_pct = 0.03; updates.scale_out_step1_qty = 0.30
                updates.scale_out_step2_pct = 0.06; updates.scale_out_step2_qty = 0.40
                updates.scale_out_step3_pct = 0.12; updates.scale_out_step3_qty = 0.20
              } else if (preset === 'custom') {
                updates.scale_out_step1_pct = config.scale_out_step1_pct || 0.02
                updates.scale_out_step1_qty = config.scale_out_step1_qty || 0.30
              }
              onChange({ ...config, ...updates })
            }}
            disabled={disabled}
            className="w-32 px-2 py-1 rounded text-xs"
            style={{ background: '#1E2329', border: '1px solid #2B3139', color: '#EAECEF' }}
            options={[
              { value: 'none', label: ts(riskControl.presetNone, language) },
              { value: 'conservative', label: ts(riskControl.presetConservative, language) },
              { value: 'moderate', label: ts(riskControl.presetModerate, language) },
              { value: 'aggressive', label: ts(riskControl.presetAggressive, language) },
              { value: 'custom', label: ts(riskControl.presetCustom, language) },
            ]}
          />
        </div>

        {config.scale_out_preset === 'custom' && (
          <div className="grid grid-cols-3 gap-3">
            {[1, 2, 3].map((step) => (
              <div key={step} className="p-3 rounded-lg" style={{ background: '#0B0E11', border: '1px solid #2B3139' }}>
                <span className="text-xs font-medium block mb-2" style={{ color: '#EAECEF' }}>
                  {step === 1 ? ts(riskControl.step1, language) : step === 2 ? ts(riskControl.step2, language) : ts(riskControl.step3, language)}
                </span>
                <div className="space-y-2">
                  <div>
                    <span className="text-[10px] block mb-0.5" style={{ color: '#848E9C' }}>{ts(riskControl.profitPct, language)}</span>
                    <div className="flex items-center gap-1">
                      <input
                        type="number"
                        value={(((config as any)[`scale_out_step${step}_pct`] ?? 0) * 100).toFixed(0)}
                        onChange={(e) => !disabled && updateField(`scale_out_step${step}_pct` as any, parseFloat(e.target.value) / 100)}
                        disabled={disabled}
                        min={0}
                        max={50}
                        step={1}
                        className="w-14 px-2 py-1 rounded text-xs"
                        style={{ background: '#1E2329', border: '1px solid #2B3139', color: '#EAECEF' }}
                      />
                      <span className="text-[10px]" style={{ color: '#848E9C' }}>%</span>
                    </div>
                  </div>
                  <div>
                    <span className="text-[10px] block mb-0.5" style={{ color: '#848E9C' }}>{ts(riskControl.closePortion, language)}</span>
                    <div className="flex items-center gap-1">
                      <input
                        type="number"
                        value={(((config as any)[`scale_out_step${step}_qty`] ?? 0) * 100).toFixed(0)}
                        onChange={(e) => !disabled && updateField(`scale_out_step${step}_qty` as any, parseFloat(e.target.value) / 100)}
                        disabled={disabled}
                        min={0}
                        max={100}
                        step={5}
                        className="w-14 px-2 py-1 rounded text-xs"
                        style={{ background: '#1E2329', border: '1px solid #2B3139', color: '#EAECEF' }}
                      />
                      <span className="text-[10px]" style={{ color: '#848E9C' }}>%</span>
                    </div>
                  </div>
                </div>
              </div>
            ))}
          </div>
        )}
      </div>
    </div>
  )
}
