import { Brain, BarChart2, FlaskConical } from 'lucide-react'
import type { AIQualityConfig } from '../../types'
import { aiQuality, ts } from '../../i18n/strategy-translations'
import { NofxSelect } from '../ui/select'

interface AIQualityEditorProps {
  config: AIQualityConfig
  onChange: (config: AIQualityConfig) => void
  disabled?: boolean
  language: string
}

export function AIQualityEditor({
  config,
  onChange,
  disabled,
  language,
}: AIQualityEditorProps) {
  const updateField = <K extends keyof AIQualityConfig>(
    key: K,
    value: AIQualityConfig[K]
  ) => {
    if (!disabled) {
      onChange({ ...config, [key]: value })
    }
  }

  return (
    <div className="space-y-6">
      {/* Quality Tracking Toggle */}
      <div>
        <div className="flex items-center gap-2 mb-4">
          <BarChart2 className="w-5 h-5" style={{ color: '#F0B90B' }} />
          <h3 className="font-medium" style={{ color: '#EAECEF' }}>
            {ts(aiQuality.title, language)}
          </h3>
        </div>

        <div
          className="flex items-center justify-between p-2.5 rounded-lg cursor-pointer mb-4"
          style={{ background: 'rgba(240, 185, 11, 0.05)', border: '1px solid rgba(240, 185, 11, 0.15)' }}
          onClick={() => updateField('enable_quality_tracking', !config.enable_quality_tracking)}
        >
          <div className="flex items-center gap-3">
            <div className="w-8 h-8 rounded-lg flex items-center justify-center" style={{ background: 'rgba(240, 185, 11, 0.1)' }}>
              <Brain className="w-4 h-4" style={{ color: '#F0B90B' }} />
            </div>
            <div>
              <span className="text-sm font-medium" style={{ color: '#EAECEF' }}>
                {ts(aiQuality.enableQualityTracking, language)}
              </span>
              <p className="text-xs mt-0.5" style={{ color: '#848E9C' }}>
                {ts(aiQuality.enableQualityTrackingDesc, language)}
              </p>
            </div>
          </div>
          <input
            type="checkbox"
            checked={config.enable_quality_tracking || false}
            onChange={(e) => updateField('enable_quality_tracking', e.target.checked)}
            disabled={disabled}
            className="w-5 h-5 rounded accent-yellow-500"
          />
        </div>

        {config.enable_quality_tracking && (
          <div className="grid grid-cols-2 gap-4">
            <div className="p-4 rounded-lg" style={{ background: '#0B0E11', border: '1px solid #2B3139' }}>
              <label className="block text-sm mb-1" style={{ color: '#EAECEF' }}>
                {ts(aiQuality.evaluationWindow, language)}
              </label>
              <p className="text-xs mb-2" style={{ color: '#848E9C' }}>
                {ts(aiQuality.evaluationWindowDesc, language)}
              </p>
              <NofxSelect
                value={config.evaluation_window || 20}
                onChange={(val) => !disabled && updateField('evaluation_window', parseInt(val) || 20)}
                disabled={disabled}
                className="w-20 px-2 py-1 rounded text-xs"
                style={{ background: '#1E2329', border: '1px solid #2B3139', color: '#EAECEF' }}
                options={[
                  { value: 10, label: '10' },
                  { value: 20, label: '20' },
                  { value: 30, label: '30' },
                  { value: 50, label: '50' },
                ]}
              />
            </div>
            <div className="p-4 rounded-lg" style={{ background: '#0B0E11', border: '1px solid #2B3139' }}>
              <label className="block text-sm mb-1" style={{ color: '#EAECEF' }}>
                {ts(aiQuality.winRateThreshold, language)}
              </label>
              <p className="text-xs mb-2" style={{ color: '#848E9C' }}>
                {ts(aiQuality.winRateThresholdDesc, language)}
              </p>
              <NofxSelect
                value={config.win_rate_threshold || 40}
                onChange={(val) => !disabled && updateField('win_rate_threshold', parseInt(val) || 40)}
                disabled={disabled}
                className="w-20 px-2 py-1 rounded text-xs"
                style={{ background: '#1E2329', border: '1px solid #2B3139', color: '#EAECEF' }}
                options={[
                  { value: 30, label: '30%' },
                  { value: 40, label: '40%' },
                  { value: 50, label: '50%' },
                  { value: 60, label: '60%' },
                ]}
              />
            </div>
          </div>
        )}
      </div>

      {/* Prompt A/B Test */}
      <div>
        <div className="flex items-center gap-2 mb-4">
          <FlaskConical className="w-5 h-5" style={{ color: '#a855f7' }} />
          <h3 className="font-medium" style={{ color: '#EAECEF' }}>
            {ts(aiQuality.enablePromptABTest, language)}
          </h3>
        </div>

        <div
          className="flex items-center justify-between p-2.5 rounded-lg cursor-pointer mb-4"
          style={{ background: 'rgba(168, 85, 247, 0.05)', border: '1px solid rgba(168, 85, 247, 0.15)' }}
          onClick={() => updateField('enable_prompt_ab_test', !config.enable_prompt_ab_test)}
        >
          <div className="flex items-center gap-3">
            <div className="w-8 h-8 rounded-lg flex items-center justify-center" style={{ background: 'rgba(168, 85, 247, 0.1)' }}>
              <FlaskConical className="w-4 h-4" style={{ color: '#a855f7' }} />
            </div>
            <div>
              <span className="text-sm font-medium" style={{ color: '#EAECEF' }}>
                {ts(aiQuality.enablePromptABTest, language)}
              </span>
              <p className="text-xs mt-0.5" style={{ color: '#848E9C' }}>
                {ts(aiQuality.enablePromptABTestDesc, language)}
              </p>
            </div>
          </div>
          <input
            type="checkbox"
            checked={config.enable_prompt_ab_test || false}
            onChange={(e) => updateField('enable_prompt_ab_test', e.target.checked)}
            disabled={disabled}
            className="w-5 h-5 rounded accent-purple-500"
          />
        </div>

        {config.enable_prompt_ab_test && (
          <div className="space-y-4">
            <div className="p-4 rounded-lg" style={{ background: '#0B0E11', border: '1px solid #2B3139' }}>
              <label className="block text-sm mb-1" style={{ color: '#EAECEF' }}>
                {ts(aiQuality.abSplitRatio, language)}
              </label>
              <p className="text-xs mb-2" style={{ color: '#848E9C' }}>
                {ts(aiQuality.abSplitRatioDesc, language)}
              </p>
              <NofxSelect
                value={Math.round((config.ab_test_split_ratio || 0.3) * 100)}
                onChange={(val) => !disabled && updateField('ab_test_split_ratio', (parseInt(val) || 30) / 100)}
                disabled={disabled}
                className="w-20 px-2 py-1 rounded text-xs"
                style={{ background: '#1E2329', border: '1px solid #2B3139', color: '#EAECEF' }}
                options={[
                  { value: 10, label: '10%' },
                  { value: 20, label: '20%' },
                  { value: 30, label: '30%' },
                  { value: 50, label: '50%' },
                ]}
              />
            </div>
          </div>
        )}
      </div>
    </div>
  )
}
