package kernel

import (
	"encoding/json"
	"fmt"
	"math"
	"nofx/logger"
	"nofx/store"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// ============================================================================
// SignalDebugRecord — one record per computed signal for LLM verification
// ============================================================================

type SignalDebugRecord struct {
	Function      string      `json:"function"`
	Symbol        string      `json:"symbol"`
	Timeframe     string      `json:"timeframe"`
	Description   string      `json:"description"`
	Formula       string      `json:"formula"`
	Inputs        interface{} `json:"inputs"`
	Outputs       interface{} `json:"outputs"`
	KlineCount    int         `json:"kline_count"`
	KlineSource   string      `json:"kline_source"`
}

// ============================================================================
// Markdown report generation
// ============================================================================

// WriteSignalDebugMarkdown writes a per-symbol Markdown report for LLM verification.
func WriteSignalDebugMarkdown(records []SignalDebugRecord, symbol string, cycleNum int, dir string) error {
	if len(records) == 0 {
		return nil
	}
	if err := os.MkdirAll(dir, 0755); err != nil {
		return fmt.Errorf("mkdir %s: %w", dir, err)
	}

	filename := filepath.Join(dir, fmt.Sprintf("%s_cycle%d.md", symbol, cycleNum))
	var sb strings.Builder

	sb.WriteString(fmt.Sprintf("# 信号计算验证报告 — %s (周期 #%d)\n\n", symbol, cycleNum))
	sb.WriteString(fmt.Sprintf("> 生成时间: %s UTC  |  本报告包含 prompt 中所有不能直接从交易所获取的计算信号，每条记录附带了输入数据、计算公式、代码输出以及验证任务，可直接复制给大模型进行手算核对。\n\n",
		time.Now().UTC().Format("2006-01-02 15:04:05")))

	for i, rec := range records {
		sb.WriteString(fmt.Sprintf("## %d. %s (%s)\n\n", i+1, rec.Function, rec.Timeframe))
		if rec.Description != "" {
			sb.WriteString(fmt.Sprintf("**功能**: %s\n\n", rec.Description))
		}
		if rec.Formula != "" {
			sb.WriteString(fmt.Sprintf("**公式**: %s\n\n", rec.Formula))
		}
		if rec.KlineSource != "" {
			sb.WriteString(fmt.Sprintf("**数据来源**: %s\n\n", rec.KlineSource))
		}

		// Inputs
		if rec.Inputs != nil {
			sb.WriteString("### 输入数据\n\n")
			switch v := rec.Inputs.(type) {
			case map[string]interface{}:
				for k, val := range v {
					if k == "klines" || k == "btc_klines" || strings.HasSuffix(k, "_klines") {
						// Klines table
						sb.WriteString(fmt.Sprintf("**%s**:\n\n", k))
						if bars, ok := val.([]map[string]interface{}); ok && len(bars) > 0 {
							sb.WriteString("| 时间(UTC) | Open | High | Low | Close | Volume |\n")
							sb.WriteString("|-----------|------|------|-----|-------|--------|\n")
							for _, bar := range bars {
								timeStr := "-"
								if ts, ok := bar["time"].(string); ok {
									timeStr = ts
								}
								sb.WriteString(fmt.Sprintf("| %s | %s | %s | %s | %s | %s |\n",
									formatCell(timeStr),
									formatCell(bar["open"]),
									formatCell(bar["high"]),
									formatCell(bar["low"]),
									formatCell(bar["close"]),
									formatCell(bar["volume"]),
								))
							}
							sb.WriteString("\n")
						}
					} else if k == "rsi_values" || strings.HasSuffix(k, "_rsi") {
						// RSI series
						sb.WriteString(fmt.Sprintf("**%s**:\n\n", k))
						if rsi, ok := val.([]float64); ok && len(rsi) > 0 {
							sb.WriteString("| 索引 | RSI |\n")
							sb.WriteString("|------|-----|\n")
							for idx, r := range rsi {
								sb.WriteString(fmt.Sprintf("| %d | %.2f |\n", idx, r))
							}
							sb.WriteString("\n")
						}
					} else if k == "ema_values" || k == "macd_values" {
						// Indicator series
						sb.WriteString(fmt.Sprintf("**%s**:\n\n", k))
						if vals, ok := val.([]float64); ok && len(vals) > 0 {
							sb.WriteString("| 索引 | 值 |\n")
							sb.WriteString("|------|-----|\n")
							for idx, v := range vals {
								sb.WriteString(fmt.Sprintf("| %d | %.6f |\n", idx, v))
							}
							sb.WriteString("\n")
						}
					} else {
						sb.WriteString(fmt.Sprintf("- **%s**: %v\n", k, val))
					}
				}
				sb.WriteString("\n")
			default:
				data, _ := json.MarshalIndent(v, "", "  ")
				sb.WriteString("```json\n")
				sb.Write(data)
				sb.WriteString("\n```\n\n")
			}
		}

		// Outputs
		if rec.Outputs != nil {
			sb.WriteString("### 代码输出\n\n")
			switch v := rec.Outputs.(type) {
			case map[string]interface{}:
				for k, val := range v {
					sb.WriteString(fmt.Sprintf("- **%s**: %v\n", k, val))
				}
			default:
				data, _ := json.MarshalIndent(v, "", "  ")
				sb.WriteString("```json\n")
				sb.Write(data)
				sb.WriteString("\n```\n")
			}
			sb.WriteString("\n")
		}

		// Verification prompt
		sb.WriteString("### 验证任务\n\n")
		sb.WriteString(buildVerificationPrompt(rec))
		sb.WriteString("\n\n---\n\n")
	}

	return os.WriteFile(filename, []byte(sb.String()), 0644)
}

func formatCell(v interface{}) string {
	if v == nil {
		return "-"
	}
	switch val := v.(type) {
	case float64:
		if val == 0 {
			return "0"
		}
		if math.Abs(val) >= 1000 {
			return fmt.Sprintf("%.2f", val)
		}
		if math.Abs(val) >= 1 {
			return fmt.Sprintf("%.4f", val)
		}
		return fmt.Sprintf("%.6f", val)
	case float32:
		return formatCell(float64(val))
	case int:
		return fmt.Sprintf("%d", val)
	case int64:
		return fmt.Sprintf("%d", val)
	case string:
		return val
	case bool:
		return fmt.Sprintf("%t", val)
	default:
		return fmt.Sprintf("%v", v)
	}
}

func buildVerificationPrompt(rec SignalDebugRecord) string {
	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("请根据本节的**输入数据**，按照**公式** `%s` 手动计算，然后与**代码输出**进行对比。", rec.Formula))
	sb.WriteString("如果结果一致，回复\"计算正确\"；如果存在偏差，请：\n")
	sb.WriteString("1. 展示你的手动计算过程\n")
	sb.WriteString("2. 指出代码输出中哪个值可能有误\n")
	sb.WriteString("3. 分析可能的错误原因（如公式理解偏差、数据对齐错误、边界条件处理不当等）\n")
	return sb.String()
}

// ============================================================================
// Auto cleanup — keep only the last N files per directory
// ============================================================================

// CleanOldDebugFiles removes old Markdown files, keeping only the most recent `keep` files
// sorted by modification time.
func CleanOldDebugFiles(dir string, keep int) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}

	type fileInfo struct {
		name string
		mod  time.Time
	}
	var files []fileInfo
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		if !strings.HasSuffix(name, ".md") {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			continue
		}
		files = append(files, fileInfo{name: name, mod: info.ModTime()})
	}

	if len(files) <= keep {
		return nil
	}

	// Sort by modification time descending
	sort.Slice(files, func(i, j int) bool {
		return files[i].mod.After(files[j].mod)
	})

	for i := keep; i < len(files); i++ {
		path := filepath.Join(dir, files[i].name)
		if err := os.Remove(path); err != nil {
			logger.Warnf("⚠️ Failed to remove old debug file %s: %v", path, err)
		}
	}
	return nil
}

// ============================================================================
// Legacy DB-based debug recorder (kept for backward compatibility)
// ============================================================================

// CalcDebugRecorder records calculation inputs/outputs for offline verification.
// Only active when StrategyConfig.EnableCalcDebug is true.
type CalcDebugRecorder struct {
	enabled    bool
	traderID   string
	cycleNum   int
	store      *store.CalcDebugStore
	pending    []*store.CalcDebugRecord
}

// NewCalcDebugRecorder creates a new recorder. Pass nil store or enabled=false to disable.
func NewCalcDebugRecorder(enabled bool, traderID string, cycleNum int, s *store.CalcDebugStore) *CalcDebugRecorder {
	if !enabled || s == nil {
		return &CalcDebugRecorder{enabled: false}
	}
	return &CalcDebugRecorder{
		enabled:  true,
		traderID: traderID,
		cycleNum: cycleNum,
		store:    s,
	}
}

// Record adds a debug record. Safe to call even when disabled (no-op).
func (r *CalcDebugRecorder) Record(functionName, symbol, timeframe string, inputParams, outputValues interface{}, klineSnapshot interface{}) {
	if !r.enabled {
		return
	}

	inputJSON := marshalJSON(inputParams)
	outputJSON := marshalJSON(outputValues)
	klineJSON := marshalJSON(klineSnapshot)

	r.pending = append(r.pending, &store.CalcDebugRecord{
		TraderID:      r.traderID,
		CycleNumber:   r.cycleNum,
		FunctionName:  functionName,
		Symbol:        symbol,
		Timeframe:     timeframe,
		InputParams:   inputJSON,
		OutputValues:  outputJSON,
		KlineSnapshot: klineJSON,
	})
}

// Flush persists all pending records to the database.
// Should be called once at the end of each cycle.
func (r *CalcDebugRecorder) Flush() {
	if !r.enabled || len(r.pending) == 0 {
		return
	}
	if err := r.store.SaveBatch(r.pending); err != nil {
		logger.Warnf("⚠️ CalcDebug flush failed: %v", err)
	}
	r.pending = nil
}

func marshalJSON(v interface{}) string {
	if v == nil {
		return "null"
	}
	data, err := json.Marshal(v)
	if err != nil {
		return `{"error": "marshal failed"}`
	}
	return string(data)
}
