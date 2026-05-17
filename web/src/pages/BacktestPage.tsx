import { useState, useEffect } from 'react'
import { useLanguage } from '../contexts/LanguageContext'
import { httpClient } from '../lib/httpClient'
import type {
  Strategy,
  BacktestResult,
  CycleReplayResult,
  TraderInfo,
} from '../types'

type Tab = 'historical' | 'replay'

interface BacktestForm {
  symbols: string
  timeframe: string
  startTime: string
  endTime: string
  initialBalance: number
  strategyId: string
  sampleInterval: number
}

interface ReplayForm {
  traderId: string
  fromCycle: number
  toCycle: number
  initialBalance: number
  model: string
}

const MODELS = ['deepseek', 'claude', 'gemini', 'grok', 'qwen', 'kimi']

function formatPct(n: number): string {
  return `${(n * 100).toFixed(2)}%`
}

function EquityChart({
  curve,
}: {
  curve: { timestamp: string; equity: number }[]
}) {
  if (curve.length < 2) return null
  const width = 600
  const height = 200
  const padding = 20

  const minEquity = Math.min(...curve.map((p) => p.equity))
  const maxEquity = Math.max(...curve.map((p) => p.equity))
  const range = maxEquity - minEquity || 1

  const points = curve
    .map((p, i) => {
      const x = padding + (i / (curve.length - 1)) * (width - padding * 2)
      const y =
        height -
        padding -
        ((p.equity - minEquity) / range) * (height - padding * 2)
      return `${x},${y}`
    })
    .join(' ')

  return (
    <svg
      width="100%"
      viewBox={`0 0 ${width} ${height}`}
      className="rounded"
      style={{ background: '#0B0E11' }}
    >
      <polyline fill="none" stroke="#0ECB81" strokeWidth={2} points={points} />
      <text x={padding} y={padding} fill="#848E9C" fontSize={10}>
        {maxEquity.toFixed(0)}
      </text>
      <text x={padding} y={height - padding + 12} fill="#848E9C" fontSize={10}>
        {minEquity.toFixed(0)}
      </text>
    </svg>
  )
}

function TabBar({
  tabs,
  active,
  onChange,
}: {
  tabs: { key: Tab; label: string }[]
  active: Tab
  onChange: (key: Tab) => void
}) {
  return (
    <div className="flex rounded-lg mb-6" style={{ background: '#1E2329' }}>
      {tabs.map((tab) => (
        <button
          key={tab.key}
          onClick={() => onChange(tab.key)}
          className="px-6 py-2.5 text-sm font-medium rounded-lg transition-colors"
          style={{
            background: active === tab.key ? '#F0B90B' : 'transparent',
            color: active === tab.key ? '#0B0E11' : '#848E9C',
          }}
        >
          {tab.label}
        </button>
      ))}
    </div>
  )
}

function InputField({
  label,
  children,
}: {
  label: string
  children: React.ReactNode
}) {
  return (
    <div>
      <label className="block text-sm mb-1" style={{ color: '#848E9C' }}>
        {label}
      </label>
      {children}
    </div>
  )
}

function inputStyle(): React.CSSProperties {
  return {
    background: '#1E2329',
    border: '1px solid #2B3139',
    color: '#EAECEF',
  }
}

// ---- Historical Backtest Tab ----
function HistoricalBacktest() {
  const { language } = useLanguage()
  const t = (zh: string, en: string) => (language === 'zh' ? zh : en)
  const [loading, setLoading] = useState(false)
  const [result, setResult] = useState<BacktestResult | null>(null)
  const [error, setError] = useState('')
  const [strategies, setStrategies] = useState<Strategy[]>([])
  const [form, setForm] = useState<BacktestForm>({
    symbols: 'BTCUSDT',
    timeframe: '1h',
    startTime: '',
    endTime: '',
    initialBalance: 10000,
    strategyId: '',
    sampleInterval: 3,
  })

  useEffect(() => {
    httpClient
      .get<any>('/api/strategies')
      .then((res) => {
        if (res.success && res.data?.strategies) {
          setStrategies(res.data.strategies)
        }
      })
      .catch(() => {})
  }, [])

  const handleRun = async () => {
    setLoading(true)
    setError('')
    setResult(null)

    try {
      const strategy = strategies?.find((s) => s.id === form.strategyId)
      if (!strategy && form.strategyId) {
        setError(t('请选择策略', 'Please select a strategy'))
        setLoading(false)
        return
      }

      const payload = {
        symbols: form.symbols.split(',').map((s) => s.trim().toUpperCase()),
        timeframe: form.timeframe,
        start_time: form.startTime
          ? new Date(form.startTime).toISOString()
          : undefined,
        end_time: form.endTime
          ? new Date(form.endTime).toISOString()
          : undefined,
        initial_balance: form.initialBalance,
        strategy_config: strategy?.config || undefined,
        sample_interval: form.sampleInterval,
      }

      const res = await httpClient.post('/api/backtest/run', payload)
      if (!res.success || !res.data) {
        throw new Error(res.message || 'Backtest failed')
      }
      setResult(res.data as BacktestResult)
    } catch (err: any) {
      setError(err.message || t('回测失败', 'Backtest failed'))
    } finally {
      setLoading(false)
    }
  }

  return (
    <div>
      {/* Form */}
      <div
        className="p-6 rounded-lg mb-8"
        style={{ background: '#0B0E11', border: '1px solid #2B3139' }}
      >
        <div className="grid grid-cols-2 gap-4 mb-4">
          <InputField label={t('交易对', 'Symbols')}>
            <input
              type="text"
              value={form.symbols}
              onChange={(e) => setForm({ ...form, symbols: e.target.value })}
              className="w-full px-3 py-2 rounded text-sm"
              style={inputStyle()}
              placeholder="BTCUSDT,ETHUSDT"
            />
          </InputField>
          <InputField label={t('时间周期', 'Timeframe')}>
            <select
              value={form.timeframe}
              onChange={(e) => setForm({ ...form, timeframe: e.target.value })}
              className="w-full px-3 py-2 rounded text-sm"
              style={inputStyle()}
            >
              <option value="5m">5m</option>
              <option value="15m">15m</option>
              <option value="1h">1h</option>
              <option value="4h">4h</option>
            </select>
          </InputField>
          <InputField label={t('开始时间', 'Start Time')}>
            <input
              type="datetime-local"
              value={form.startTime}
              onChange={(e) => setForm({ ...form, startTime: e.target.value })}
              className="w-full px-3 py-2 rounded text-sm"
              style={inputStyle()}
            />
          </InputField>
          <InputField label={t('结束时间', 'End Time')}>
            <input
              type="datetime-local"
              value={form.endTime}
              onChange={(e) => setForm({ ...form, endTime: e.target.value })}
              className="w-full px-3 py-2 rounded text-sm"
              style={inputStyle()}
            />
          </InputField>
          <InputField label={t('初始资金 (USDT)', 'Initial Balance (USDT)')}>
            <input
              type="number"
              value={form.initialBalance}
              onChange={(e) =>
                setForm({ ...form, initialBalance: Number(e.target.value) })
              }
              className="w-full px-3 py-2 rounded text-sm"
              style={inputStyle()}
            />
          </InputField>
          <InputField label={t('策略', 'Strategy')}>
            <select
              value={form.strategyId}
              onChange={(e) => setForm({ ...form, strategyId: e.target.value })}
              className="w-full px-3 py-2 rounded text-sm"
              style={inputStyle()}
            >
              <option value="">{t('选择策略', 'Select strategy')}</option>
              {strategies?.map((s) => (
                <option key={s.id} value={s.id}>
                  {s.name}
                </option>
              ))}
            </select>
          </InputField>
          <InputField label={t('采样间隔 (蜡烛)', 'Sample Interval')}>
            <input
              type="number"
              min={1}
              max={20}
              value={form.sampleInterval}
              onChange={(e) =>
                setForm({
                  ...form,
                  sampleInterval: Number(e.target.value),
                })
              }
              className="w-full px-3 py-2 rounded text-sm"
              style={inputStyle()}
            />
          </InputField>
        </div>

        <button
          onClick={handleRun}
          disabled={loading}
          className="px-6 py-2 rounded font-medium text-sm"
          style={{
            background: loading ? '#2B3139' : '#F0B90B',
            color: loading ? '#848E9C' : '#0B0E11',
          }}
        >
          {loading
            ? t('运行中...', 'Running...')
            : t('运行回测', 'Run Backtest')}
        </button>

        {error && (
          <p className="mt-3 text-sm" style={{ color: '#F6465D' }}>
            {error}
          </p>
        )}
      </div>

      {/* Results */}
      {result && (
        <div className="space-y-6">
          <div className="grid grid-cols-4 gap-4">
            <StatCard
              label={t('总收益', 'Total Return')}
              value={formatPct(result.total_return_pct)}
              color={result.total_return_pct >= 0 ? '#0ECB81' : '#F6465D'}
            />
            <StatCard
              label={t('胜率', 'Win Rate')}
              value={formatPct(result.win_rate)}
              color="#EAECEF"
            />
            <StatCard
              label={t('最大回撤', 'Max Drawdown')}
              value={formatPct(result.max_drawdown_pct)}
              color="#F6465D"
            />
            <StatCard
              label={t('交易次数', 'Trades')}
              value={String(result.total_trades)}
              color="#EAECEF"
            />
          </div>

          {result.equity_curve.length > 0 && (
            <div
              className="p-4 rounded"
              style={{
                background: '#0B0E11',
                border: '1px solid #2B3139',
              }}
            >
              <h3
                className="text-sm font-medium mb-3"
                style={{ color: '#EAECEF' }}
              >
                {t('权益曲线', 'Equity Curve')}
              </h3>
              <EquityChart curve={result.equity_curve} />
            </div>
          )}

          {result.trades.length > 0 && (
            <div
              className="p-4 rounded"
              style={{
                background: '#0B0E11',
                border: '1px solid #2B3139',
              }}
            >
              <h3
                className="text-sm font-medium mb-3"
                style={{ color: '#EAECEF' }}
              >
                {t('交易记录', 'Trade Log')}
              </h3>
              <div className="overflow-x-auto">
                <table className="w-full text-xs">
                  <thead>
                    <tr style={{ color: '#848E9C' }}>
                      <th className="text-left py-1">{t('时间', 'Time')}</th>
                      <th className="text-left py-1">{t('币种', 'Symbol')}</th>
                      <th className="text-left py-1">{t('动作', 'Action')}</th>
                      <th className="text-right py-1">{t('价格', 'Price')}</th>
                      <th className="text-right py-1">{t('盈亏', 'PnL')}</th>
                      <th className="text-right py-1">{t('权益', 'Equity')}</th>
                    </tr>
                  </thead>
                  <tbody>
                    {result.trades.map((trade) => (
                      <tr
                        key={trade.id}
                        style={{
                          color: '#EAECEF',
                          borderTop: '1px solid #2B3139',
                        }}
                      >
                        <td className="py-1">
                          {new Date(trade.timestamp).toLocaleString()}
                        </td>
                        <td className="py-1">{trade.symbol}</td>
                        <td className="py-1">{trade.action}</td>
                        <td className="text-right py-1">
                          {trade.price.toFixed(2)}
                        </td>
                        <td
                          className="text-right py-1 font-mono"
                          style={{
                            color: trade.pnl >= 0 ? '#0ECB81' : '#F6465D',
                          }}
                        >
                          {trade.pnl.toFixed(2)}
                        </td>
                        <td className="text-right py-1 font-mono">
                          {trade.equity.toFixed(2)}
                        </td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            </div>
          )}
        </div>
      )}
    </div>
  )
}

// ---- Cycle Replay Tab ----
function CycleReplay() {
  const { language } = useLanguage()
  const t = (zh: string, en: string) => (language === 'zh' ? zh : en)
  const [loading, setLoading] = useState(false)
  const [result, setResult] = useState<CycleReplayResult | null>(null)
  const [error, setError] = useState('')
  const [traders, setTraders] = useState<TraderInfo[]>([])
  const [form, setForm] = useState<ReplayForm>({
    traderId: '',
    fromCycle: 1,
    toCycle: 100,
    initialBalance: 10000,
    model: 'deepseek',
  })

  useEffect(() => {
    httpClient
      .get<any>('/api/my-traders')
      .then((res) => {
        if (res.success && Array.isArray(res.data)) {
          setTraders(res.data)
          if (res.data.length > 0) {
            setForm((prev) => ({ ...prev, traderId: res.data[0].trader_id }))
          }
        }
      })
      .catch(() => {})
  }, [])

  const handleRun = async () => {
    setLoading(true)
    setError('')
    setResult(null)

    try {
      const payload = {
        trader_id: form.traderId,
        from_cycle: form.fromCycle,
        to_cycle: form.toCycle,
        initial_balance: form.initialBalance,
        model: form.model,
      }

      const res = await httpClient.post('/api/backtest/replay', payload)
      if (!res.success || !res.data) {
        throw new Error(res.message || t('回放回测失败', 'Replay failed'))
      }
      setResult(res.data as CycleReplayResult)
    } catch (err: any) {
      setError(err.message || t('回放回测失败', 'Replay failed'))
    } finally {
      setLoading(false)
    }
  }

  return (
    <div>
      {/* Form */}
      <div
        className="p-6 rounded-lg mb-8"
        style={{ background: '#0B0E11', border: '1px solid #2B3139' }}
      >
        <div className="grid grid-cols-2 gap-4 mb-4">
          <InputField label={t('交易员', 'Trader')}>
            <select
              value={form.traderId}
              onChange={(e) => setForm({ ...form, traderId: e.target.value })}
              className="w-full px-3 py-2 rounded text-sm"
              style={inputStyle()}
            >
              <option value="">{t('选择交易员', 'Select trader')}</option>
              {traders.map((tr) => (
                <option key={tr.trader_id} value={tr.trader_id}>
                  {tr.trader_name}
                </option>
              ))}
            </select>
          </InputField>
          <InputField label={t('AI模型', 'AI Model')}>
            <select
              value={form.model}
              onChange={(e) => setForm({ ...form, model: e.target.value })}
              className="w-full px-3 py-2 rounded text-sm"
              style={inputStyle()}
            >
              {MODELS.map((m) => (
                <option key={m} value={m}>
                  {m}
                </option>
              ))}
            </select>
          </InputField>
          <InputField label={t('起始周期', 'From Cycle')}>
            <input
              type="number"
              min={1}
              value={form.fromCycle}
              onChange={(e) =>
                setForm({ ...form, fromCycle: Number(e.target.value) })
              }
              className="w-full px-3 py-2 rounded text-sm"
              style={inputStyle()}
            />
          </InputField>
          <InputField label={t('结束周期', 'To Cycle')}>
            <input
              type="number"
              min={1}
              value={form.toCycle}
              onChange={(e) =>
                setForm({ ...form, toCycle: Number(e.target.value) })
              }
              className="w-full px-3 py-2 rounded text-sm"
              style={inputStyle()}
            />
          </InputField>
          <InputField label={t('初始资金 (USDT)', 'Initial Balance (USDT)')}>
            <input
              type="number"
              min={100}
              value={form.initialBalance}
              onChange={(e) =>
                setForm({
                  ...form,
                  initialBalance: Number(e.target.value),
                })
              }
              className="w-full px-3 py-2 rounded text-sm"
              style={inputStyle()}
            />
          </InputField>
        </div>

        <button
          onClick={handleRun}
          disabled={loading}
          className="px-6 py-2 rounded font-medium text-sm"
          style={{
            background: loading ? '#2B3139' : '#F0B90B',
            color: loading ? '#848E9C' : '#0B0E11',
          }}
        >
          {loading
            ? t('运行中...', 'Running...')
            : t('运行回放回测', 'Run Replay')}
        </button>

        {error && (
          <p className="mt-3 text-sm" style={{ color: '#F6465D' }}>
            {error}
          </p>
        )}
      </div>

      {/* Results */}
      {result && (
        <div className="space-y-6">
          {/* Summary stats */}
          <div className="grid grid-cols-4 gap-4">
            <StatCard
              label={t('总周期数', 'Total Cycles')}
              value={String(result.total_cycles)}
              color="#EAECEF"
            />
            <StatCard
              label={t('匹配次数', 'Matches')}
              value={`${result.match_count}/${result.total_cycles}`}
              color="#0ECB81"
            />
            <StatCard
              label={t('匹配率', 'Match Rate')}
              value={formatPct(result.match_rate)}
              color={result.match_rate >= 0.7 ? '#0ECB81' : '#F6465D'}
            />
            <StatCard
              label={t('配置资金', 'Balance')}
              value={`$${result.config.initial_balance.toLocaleString()}`}
              color="#EAECEF"
            />
          </div>

          {/* Per-cycle comparison table */}
          {result.comparisons.length > 0 && (
            <div
              className="p-4 rounded"
              style={{
                background: '#0B0E11',
                border: '1px solid #2B3139',
              }}
            >
              <h3
                className="text-sm font-medium mb-3"
                style={{ color: '#EAECEF' }}
              >
                {t('逐周期对比', 'Per-Cycle Comparison')}
              </h3>
              <div className="overflow-x-auto">
                <table className="w-full text-xs">
                  <thead>
                    <tr style={{ color: '#848E9C' }}>
                      <th className="text-left py-1">{t('周期', 'Cycle')}</th>
                      <th className="text-left py-1">{t('时间', 'Time')}</th>
                      <th className="text-left py-1">
                        {t('原始操作', 'Original')}
                      </th>
                      <th className="text-left py-1">{t('新操作', 'New')}</th>
                      <th className="text-left py-1">{t('匹配', 'Match')}</th>
                      <th className="text-right py-1">{t('价格', 'Price')}</th>
                      <th className="text-left py-1">
                        {t('推理', 'Reasoning')}
                      </th>
                    </tr>
                  </thead>
                  <tbody>
                    {result.comparisons.map((cmp) => (
                      <tr
                        key={cmp.cycle_number}
                        style={{
                          color: '#EAECEF',
                          borderTop: '1px solid #2B3139',
                        }}
                      >
                        <td className="py-1">{cmp.cycle_number}</td>
                        <td className="py-1">
                          {new Date(cmp.timestamp).toLocaleString()}
                        </td>
                        <td className="py-1">
                          <ActionBadge action={cmp.original_action} />
                        </td>
                        <td className="py-1">
                          <ActionBadge action={cmp.new_action} />
                        </td>
                        <td className="py-1">
                          <span
                            className="inline-block px-2 py-0.5 rounded text-xs font-medium"
                            style={{
                              background: cmp.match ? '#0ECB8120' : '#F6465D20',
                              color: cmp.match ? '#0ECB81' : '#F6465D',
                            }}
                          >
                            {cmp.match ? t('是', 'Yes') : t('否', 'No')}
                          </span>
                        </td>
                        <td className="text-right py-1 font-mono">
                          ${cmp.price.toFixed(2)}
                        </td>
                        <td
                          className="py-1 max-w-xs truncate"
                          title={cmp.reasoning}
                        >
                          {cmp.reasoning || '-'}
                        </td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            </div>
          )}
        </div>
      )}
    </div>
  )
}

// ---- Shared Components ----

function StatCard({
  label,
  value,
  color,
}: {
  label: string
  value: string
  color: string
}) {
  return (
    <div
      className="p-4 rounded"
      style={{ background: '#0B0E11', border: '1px solid #2B3139' }}
    >
      <p className="text-xs" style={{ color: '#848E9C' }}>
        {label}
      </p>
      <p className="text-lg font-mono font-bold" style={{ color }}>
        {value}
      </p>
    </div>
  )
}

function ActionBadge({ action }: { action: string }) {
  if (!action) return <span style={{ color: '#848E9C' }}>-</span>

  const colors: Record<string, { bg: string; fg: string }> = {
    open_long: { bg: '#0ECB8120', fg: '#0ECB81' },
    open_short: { bg: '#F6465D20', fg: '#F6465D' },
    close_long: { bg: '#F0B90B20', fg: '#F0B90B' },
    close_short: { bg: '#F0B90B20', fg: '#F0B90B' },
    hold: { bg: '#848E9C20', fg: '#848E9C' },
    wait: { bg: '#848E9C20', fg: '#848E9C' },
    error: { bg: '#F6465D20', fg: '#F6465D' },
  }

  const style = colors[action] || { bg: '#848E9C20', fg: '#848E9C' }

  const labels: Record<string, string> = {
    open_long: '多开',
    open_short: '空开',
    close_long: '多平',
    close_short: '空平',
    hold: '持有',
    wait: '等待',
    error: '错误',
  }

  return (
    <span
      className="inline-block px-2 py-0.5 rounded text-xs font-medium"
      style={{
        background: style.bg,
        color: style.fg,
      }}
    >
      {labels[action] || action}
    </span>
  )
}

// ---- Main Page ----
export function BacktestPage() {
  const { language } = useLanguage()
  const t = (zh: string, en: string) => (language === 'zh' ? zh : en)
  const [activeTab, setActiveTab] = useState<Tab>('historical')

  return (
    <div className="max-w-5xl mx-auto px-4 py-8">
      <h1 className="text-2xl font-bold mb-6" style={{ color: '#EAECEF' }}>
        {t('回测沙盒', 'Backtest Sandbox')}
      </h1>

      <TabBar
        tabs={[
          { key: 'historical', label: t('历史回测', 'Historical') },
          { key: 'replay', label: t('周期回放', 'Cycle Replay') },
        ]}
        active={activeTab}
        onChange={setActiveTab}
      />

      {activeTab === 'historical' && <HistoricalBacktest />}
      {activeTab === 'replay' && <CycleReplay />}
    </div>
  )
}
