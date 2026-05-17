package kernel

import (
	"fmt"
	"math"
	"nofx/logger"
	"nofx/market"
	"nofx/store"
	"time"
)

// ComputeSignals computes all pre-computed signals for a single market data point.
// If debugDir is non-empty, a per-symbol Markdown report is written for LLM verification.
func ComputeSignals(data *market.Data, vetoConfig store.QuantitativeVetoConfig, debugDir string, cycleNum int) *market.PreComputedSignals {
	if data == nil {
		return &market.PreComputedSignals{}
	}

	s := &market.PreComputedSignals{}
	var records []SignalDebugRecord

	computeConsolidation(s, data, vetoConfig)
	if td, ok := data.TimeframeData["15m"]; ok && len(td.Klines) >= 20 {
		records = append(records, SignalDebugRecord{
			Function:    "computeConsolidation",
			Symbol:      data.Symbol,
			Timeframe:   "15m",
			Description: "基于15m布林带宽度检测横盘整理程度。宽度 = (上轨 - 下轨) / 中轨 × 100。",
			Formula:     "width = (upper - lower) / middle * 100; threshold 默认 0.3",
			Inputs: map[string]interface{}{
				"boll_middle_last": lastValue(td.BOLLMiddle),
				"boll_upper_last":  lastValue(td.BOLLUpper),
				"boll_lower_last":  lastValue(td.BOLLLower),
				"threshold":        vetoConfig.BollingerWidth.Value,
			},
			Outputs: map[string]interface{}{
				"consolidation_score": s.ConsolidationScore,
				"consolidation_label": s.ConsolidationLabel,
				"is_consolidating":    s.IsConsolidating,
			},
			KlineCount:  len(td.Klines),
			KlineSource: fmt.Sprintf("15m K线数据（共%d根，布林带由全部可用K线计算）", len(td.Klines)),
		})
	}

	computeVolatility(s, data)
	if td, ok := data.TimeframeData["1h"]; ok && len(td.Klines) >= 20 {
		records = append(records, SignalDebugRecord{
			Function:    "computeVolatility",
			Symbol:      data.Symbol,
			Timeframe:   "1h",
			Description: "基于1h K线计算ATR14、波动率档位及历史分位。",
			Formula:     "ATR14 = average(true_range, 14); atrPct = ATR14 / price * 100; percentile = count(histATR% < atrPct) / total",
			Inputs: map[string]interface{}{
				"current_price":     data.CurrentPrice,
				"last_15_klines":    formatKlines(td.Klines, 15),
				"total_klines_used": len(td.Klines),
			},
			Outputs: map[string]interface{}{
				"atr14_value":       fmt.Sprintf("%.6f", s.ATR14Value),
				"atr_percent":       fmt.Sprintf("%.4f%%", s.ATR14Value/data.CurrentPrice*100),
				"volatility_regime": s.VolatilityRegime,
				"atr_percentile":    fmt.Sprintf("%.2f", s.ATRPercentile),
			},
			KlineCount:  len(td.Klines),
			KlineSource: fmt.Sprintf("1h K线数据（共%d根，ATR14使用最后15根，历史分位使用全部可用K线）", len(td.Klines)),
		})
	}

	computeSharpMove(s, data, vetoConfig)
	tfSharp := vetoConfig.SharpMove.Timeframe
	if tfSharp == "" {
		tfSharp = "15m"
	}
	if td, ok := data.TimeframeData[tfSharp]; ok && len(td.Klines) >= 5 {
		n := len(td.Klines)
		records = append(records, SignalDebugRecord{
			Function:    "computeSharpMove",
			Symbol:      data.Symbol,
			Timeframe:   tfSharp,
			Description: "检测近5根K线是否出现超过阈值的大幅波动。",
			Formula:     "change = (close[n-1] - close[n-5]) / close[n-5] * 100",
			Inputs: map[string]interface{}{
				"close_n-5": td.Klines[n-5].Close,
				"close_n-1": td.Klines[n-1].Close,
				"threshold": vetoConfig.SharpMove.Value,
			},
			Outputs: map[string]interface{}{
				"sharp_move_pct":       fmt.Sprintf("%.4f%%", s.SharpMovePct),
				"has_recent_sharp_move": s.HasRecentSharpMove,
				"sharp_move_direction":  s.SharpMoveDirection,
			},
			KlineCount:  5,
			KlineSource: fmt.Sprintf("%s K线数据（使用最后5根）", tfSharp),
		})
	}

	computeVolumeAnomaly(s, data)
	if td, ok := data.TimeframeData["15m"]; ok && len(td.Klines) >= 20 {
		n := len(td.Klines)
		vols := make([]float64, 20)
		for i := 0; i < 20; i++ {
			vols[i] = td.Klines[n-20+i].Volume
		}
		currentVol := td.Klines[n-1].Volume
		if currentVol == 0 && n >= 2 {
			currentVol = td.Klines[n-2].Volume
		}
		records = append(records, SignalDebugRecord{
			Function:    "computeVolumeAnomaly",
			Symbol:      data.Symbol,
			Timeframe:   "15m",
			Description: "计算当前成交量与最近20根K线平均成交量的比值。",
			Formula:     "avgVol = Σ(volume[n-20..n-1]) / 20; ratio = currentVol / avgVol; anomaly = ratio > 2.0",
			Inputs: map[string]interface{}{
				"last_20_volumes": vols,
				"current_volume":  currentVol,
			},
			Outputs: map[string]interface{}{
				"volume_ratio":   fmt.Sprintf("%.4f", s.VolumeRatio),
				"volume_anomaly": s.VolumeAnomaly,
			},
			KlineCount:  20,
			KlineSource: "15m K线数据（使用最后20根计算均值，当前取最后1根，若为0则回退1根）",
		})
	}

	computeTimeframeBias(s, data, vetoConfig)
	if data.CurrentPrice > 0 {
		biasInputs := map[string]interface{}{"current_price": data.CurrentPrice, "macd_threshold_pct": vetoConfig.SignalStrength.Threshold}
		biasOutputs := map[string]interface{}{}
		for _, tf := range []string{"4h", "1h", "15m"} {
			if td, ok := data.TimeframeData[tf]; ok {
				ema20 := lastValue(td.EMA20Values)
				macd := lastValue(td.MACDValues)
				biasInputs[tf+"_ema20"] = ema20
				biasInputs[tf+"_macd"] = macd
				switch tf {
				case "1h":
					biasOutputs["tf1h_bias"] = s.TF1hBias
					biasOutputs["tf1h_macd"] = s.TF1hMACD
				case "15m":
					biasOutputs["tf15m_bias"] = s.TF15mBias
					biasOutputs["tf15m_macd"] = s.TF15mMACD
				case "4h":
					biasOutputs["tf4h_bias"] = s.TF4hBias
					biasOutputs["tf4h_macd"] = s.TF4hMACD
				}
			}
		}
		records = append(records, SignalDebugRecord{
			Function:    "computeTimeframeBias",
			Symbol:      data.Symbol,
			Timeframe:   "4h/1h/15m",
			Description: "基于各周期的EMA20和MACD判断多空偏向。",
			Formula:     "isBullish = price > ema20; macdThreshold = price * (threshold / 100); bullish确认 = isBullish && macd > macdThreshold",
			Inputs:      biasInputs,
			Outputs:     biasOutputs,
			KlineCount:  0,
			KlineSource: "使用各周期预计算的EMA20和MACD最后值（非原始K线）",
		})
	}

	computeOIContext(s, data)
	// OI enrichment is done in engine_analysis.go; record raw OI here if available
	if data.OpenInterest != nil && data.OpenInterest.Latest > 0 {
		records = append(records, SignalDebugRecord{
			Function:    "computeOIContext",
			Symbol:      data.Symbol,
			Timeframe:   "-",
			Description: "持仓兴趣(OI)原始数据快照。",
			Formula:     "-",
			Inputs: map[string]interface{}{
				"open_interest_latest": data.OpenInterest.Latest,
			},
			Outputs: map[string]interface{}{
				"oi_change_pct":      s.OIChangePct,
				"oi_delta_value":     s.OIDeltaValue,
				"price_oi_alignment": s.PriceOIAlignment,
			},
			KlineCount:  0,
			KlineSource: "来自交易所OI接口（非K线计算）",
		})
	}

	computeMultiTFVolume(s, data)
	for _, tfRec := range []struct {
		key    string
		label  string
		setter string
	}{
		{"1h", "1h", "volume_ratio_1h"},
		{"4h", "4h", "volume_ratio_4h"},
	} {
		if td, ok := data.TimeframeData[tfRec.key]; ok && len(td.Klines) >= 20 {
			n := len(td.Klines)
			vols := make([]float64, 20)
			for i := 0; i < 20; i++ {
				vols[i] = td.Klines[n-20+i].Volume
			}
			var ratio float64
			switch tfRec.key {
			case "1h":
				ratio = s.VolumeRatio1h
			case "4h":
				ratio = s.VolumeRatio4h
			}
			records = append(records, SignalDebugRecord{
				Function:    "computeMultiTFVolume",
				Symbol:      data.Symbol,
				Timeframe:   tfRec.key,
				Description: fmt.Sprintf("计算%s周期当前成交量与最近20根均值的比值。", tfRec.key),
				Formula:     "avg = Σ(volume[n-20..n-1]) / 20; ratio = current / avg",
				Inputs: map[string]interface{}{
					"last_20_volumes": vols,
					"current_volume":  td.Klines[n-1].Volume,
				},
				Outputs: map[string]interface{}{
					tfRec.setter: fmt.Sprintf("%.4f", ratio),
				},
				KlineCount:  20,
				KlineSource: fmt.Sprintf("%s K线数据（使用最后20根）", tfRec.key),
			})
		}
	}

	computeOBV(s, data)
	if td, ok := data.TimeframeData["15m"]; ok && len(td.Klines) >= 20 {
		records = append(records, SignalDebugRecord{
			Function:    "computeOBV",
			Symbol:      data.Symbol,
			Timeframe:   "15m",
			Description: "计算能量潮(OBV)趋势。收盘高于前一根则加成交量，低于则减。",
			Formula:     "if close[i] > close[i-1]: obv += volume[i]; elif close[i] < close[i-1]: obv -= volume[i]; trend = obv[n-1] - obv[n-10]",
			Inputs: map[string]interface{}{
				"last_20_klines": formatKlines(td.Klines, 20),
			},
			Outputs: map[string]interface{}{
				"obv_trend": s.OBVTrend,
			},
			KlineCount:  20,
			KlineSource: "15m K线数据（使用最后20根，比较第10根与最后1根的OBV差）",
		})
	}

	computeVWAP(s, data)
	if td, ok := data.TimeframeData["15m"]; ok && len(td.Klines) >= 20 {
		vwapKlines := formatKlines(td.Klines, 20)
		records = append(records, SignalDebugRecord{
			Function:    "computeVWAP",
			Symbol:      data.Symbol,
			Timeframe:   "15m",
			Description: "计算最近20根K线的成交量加权平均价(VWAP)，并求当前价格与VWAP的比值。",
			Formula:     "typical = (high + low + close) / 3; vwap = Σ(typical * volume) / Σ(volume); ratio = current_price / vwap",
			Inputs: map[string]interface{}{
				"current_price":  data.CurrentPrice,
				"last_20_klines": vwapKlines,
			},
			Outputs: map[string]interface{}{
				"vwap_ratio": fmt.Sprintf("%.6f", s.VWAPRatio),
			},
			KlineCount:  20,
			KlineSource: "15m K线数据（使用最后20根）",
		})
	}

	computeRSIDivergence(s, data)
	if td, ok := data.TimeframeData["15m"]; ok && len(td.Klines) >= 30 && len(td.RSI7Values) >= 30 {
		offset := len(td.Klines) - len(td.RSI7Values)
		if offset < 0 {
			offset = 0
		}
		records = append(records, SignalDebugRecord{
			Function:    "computeRSIDivergence",
			Symbol:      data.Symbol,
			Timeframe:   "15m",
			Description: "检测RSI顶/底背离：将最近20根分为前后两半，比较后半段的极端价格与RSI是否反向。",
			Formula:     "bullish: priceLow2 < priceLow1 && rsiLow2 > rsiLow1; bearish: priceHigh2 > priceHigh1 && rsiHigh2 < rsiHigh1",
			Inputs: map[string]interface{}{
				"last_30_klines":      formatKlines(td.Klines, 30),
				"aligned_rsi7_values": formatAlignedRSI(td.Klines, td.RSI7Values, 30),
				"offset_note":         fmt.Sprintf("RSI与K线对齐偏移量=%d (len(klines)=%d, len(rsi)=%d)", offset, len(td.Klines), len(td.RSI7Values)),
			},
			Outputs: map[string]interface{}{
				"rsi_bullish_div": s.RSIBullishDiv,
				"rsi_bearish_div": s.RSIBearishDiv,
			},
			KlineCount:  30,
			KlineSource: "15m K线数据（使用最后30根Close + 对齐后的RSI7）",
		})
	}

	computeRSIDivergenceAlert(s, data)
	if td, ok := data.TimeframeData["15m"]; ok && len(td.Klines) >= 22 && len(td.RSI7Values) >= 22 {
		offset := len(td.Klines) - len(td.RSI7Values)
		if offset < 0 {
			offset = 0
		}
		records = append(records, SignalDebugRecord{
			Function:    "computeRSIDivergenceAlert",
			Symbol:      data.Symbol,
			Timeframe:   "15m",
			Description: "检测 imminent RSI 背离预警：当前价格突破前20根极端值，但RSI未同步突破。",
			Formula:     "底背离预警: currentClose < min(close[n-21..n-2]) && currentRSI > rsiAtMinClose; 顶背离预警: currentClose > max(close[n-21..n-2]) && currentRSI < rsiAtMaxClose",
			Inputs: map[string]interface{}{
				"last_22_klines":      formatKlines(td.Klines, 22),
				"aligned_rsi7_values": formatAlignedRSI(td.Klines, td.RSI7Values, 22),
				"offset_note":         fmt.Sprintf("RSI与K线对齐偏移量=%d (len(klines)=%d, len(rsi)=%d)", offset, len(td.Klines), len(td.RSI7Values)),
			},
			Outputs: map[string]interface{}{
				"rsi_divergence_alert": s.RSIDivergenceAlert,
			},
			KlineCount:  22,
			KlineSource: "15m K线数据（使用最后22根Close + 对齐后的RSI7）",
		})
	}

	if debugDir != "" && len(records) > 0 {
		if err := WriteSignalDebugMarkdown(records, data.Symbol, cycleNum, debugDir); err != nil {
			logger.Warnf("⚠️ Failed to write signal debug markdown for %s cycle %d: %v", data.Symbol, cycleNum, err)
		}
		if err := CleanOldDebugFiles(debugDir, 100); err != nil {
			logger.Warnf("⚠️ Failed to clean old debug files in %s: %v", debugDir, err)
		}
	}

	return s
}

func computeConsolidation(s *market.PreComputedSignals, data *market.Data, vetoConfig store.QuantitativeVetoConfig) {
	td15m, ok := data.TimeframeData["15m"]
	if !ok || len(td15m.Klines) < 20 {
		return
	}

	n := len(td15m.BOLLMiddle)
	if n > 0 && len(td15m.BOLLUpper) >= n && len(td15m.BOLLLower) >= n {
		middle := td15m.BOLLMiddle[n-1]
		if middle > 0 {
			width := (td15m.BOLLUpper[n-1] - td15m.BOLLLower[n-1]) / middle * 100
			threshold := vetoConfig.BollingerWidth.Value
			if threshold <= 0 {
				threshold = 0.3
			}

			if width < threshold*0.5 {
				s.ConsolidationScore = 2
				s.ConsolidationLabel = "tight"
				s.IsConsolidating = true
			} else if width < threshold {
				s.ConsolidationScore = 1
				s.ConsolidationLabel = "moderate"
				s.IsConsolidating = true
			} else {
				s.ConsolidationScore = 0
				s.ConsolidationLabel = "none"
			}
		}
	}
}

func computeVolatility(s *market.PreComputedSignals, data *market.Data) {
	td1h, ok := data.TimeframeData["1h"]
	if !ok || len(td1h.Klines) < 20 {
		return
	}

	klines := td1h.Klines
	atr := computeATR(klines, 14)
	if atr <= 0 {
		return
	}

	price := data.CurrentPrice
	if price <= 0 {
		return
	}

	s.ATR14Value = atr
	atrPct := atr / price * 100

	switch {
	case atrPct < 0.5:
		s.VolatilityRegime = "low"
	case atrPct < 1.5:
		s.VolatilityRegime = "normal"
	case atrPct < 3.0:
		s.VolatilityRegime = "high"
	default:
		s.VolatilityRegime = "extreme"
	}

	// Calculate historical ATR% series for percentile (using available Klines)
	historicalATRPcts := make([]float64, 0, len(klines)-14)
	for i := 14; i < len(klines); i++ {
		histATR := computeATR(klines[:i+1], 14)
		histClose := klines[i].Close
		if histATR > 0 && histClose > 0 {
			historicalATRPcts = append(historicalATRPcts, histATR/histClose*100)
		}
	}
	if len(historicalATRPcts) > 0 {
		s.ATRPercentile = calculatePercentile(historicalATRPcts, atrPct)
	}
}

func computeSharpMove(s *market.PreComputedSignals, data *market.Data, vetoConfig store.QuantitativeVetoConfig) {
	tf := vetoConfig.SharpMove.Timeframe
	if tf == "" {
		tf = "15m"
	}

	td, ok := data.TimeframeData[tf]
	if !ok || len(td.Klines) < 5 {
		return
	}

	klines := td.Klines
	n := len(klines)
	if klines[n-5].Close <= 0 {
		return
	}

	change := (klines[n-1].Close - klines[n-5].Close) / klines[n-5].Close * 100
	s.SharpMovePct = change

	threshold := vetoConfig.SharpMove.Value
	if threshold <= 0 {
		threshold = 1.5
	}

	if math.Abs(change) > threshold {
		s.HasRecentSharpMove = true
		if change > 0 {
			s.SharpMoveDirection = "up"
		} else {
			s.SharpMoveDirection = "down"
		}
	} else {
		s.SharpMoveDirection = "none"
	}
}

func computeVolumeAnomaly(s *market.PreComputedSignals, data *market.Data) {
	td15m, ok := data.TimeframeData["15m"]
	if !ok || len(td15m.Klines) < 20 {
		return
	}

	klines := td15m.Klines
	n := len(klines)

	sum := 0.0
	for i := n - 20; i < n; i++ {
		sum += klines[i].Volume
	}
	avgVol := sum / 20.0

	if avgVol <= 0 {
		return
	}

	// Use last completed bar (n-2) because n-1 is the in-progress bar whose Volume may be 0
	currentVol := klines[n-1].Volume
	if currentVol == 0 && n >= 2 {
		currentVol = klines[n-2].Volume
	}
	s.VolumeRatio = currentVol / avgVol
	s.VolumeAnomaly = s.VolumeRatio > 2.0
}

func computeTimeframeBias(s *market.PreComputedSignals, data *market.Data, vetoConfig store.QuantitativeVetoConfig) {
	price := data.CurrentPrice
	if price <= 0 {
		return
	}

	macdThresholdPct := vetoConfig.SignalStrength.Threshold
	if macdThresholdPct <= 0 {
		macdThresholdPct = 0.05
	}

	for _, tf := range []string{"4h", "1h", "15m"} {
		td, ok := data.TimeframeData[tf]
		if !ok {
			continue
		}

		var ema20, macd float64
		hasEMA := false
		hasMACD := false

		if len(td.EMA20Values) > 0 {
			ema20 = td.EMA20Values[len(td.EMA20Values)-1]
			hasEMA = true
		}
		if len(td.MACDValues) > 0 {
			macd = td.MACDValues[len(td.MACDValues)-1]
			hasMACD = true
		}

		if !hasEMA {
			continue
		}

		isBullish := price > ema20

		bias := "neutral"
		if hasMACD {
			macdThreshold := price * (macdThresholdPct / 100)
			if isBullish && macd > macdThreshold {
				bias = "bullish"
			} else if !isBullish && macd < -macdThreshold {
				bias = "bearish"
			} else if isBullish {
				bias = "lean_bullish"
			} else {
				bias = "lean_bearish"
			}
		} else {
			if isBullish {
				bias = "lean_bullish"
			} else {
				bias = "lean_bearish"
			}
		}

		switch tf {
		case "1h":
			s.TF1hBias = bias
			if hasMACD {
				s.TF1hMACD = macd
			}
		case "15m":
			s.TF15mBias = bias
			if hasMACD {
				s.TF15mMACD = macd
			}
		case "4h":
			s.TF4hBias = bias
			if hasMACD {
				s.TF4hMACD = macd
			}
		}
	}
}

func computeOIContext(s *market.PreComputedSignals, data *market.Data) {
	// Only set OI change percentage from raw OI data.
	// PriceOIAlignment is set later in engine_analysis.go when OITopDataMap is available,
	// which provides both price direction AND OI delta for a complete 4-value alignment.
	if data.OpenInterest == nil || data.OpenInterest.Latest <= 0 {
		return
	}
}

// computeATR computes ATR over N periods from kline data
func computeATR(klines []market.KlineBar, period int) float64 {
	if len(klines) < period+1 {
		return 0
	}

	sum := 0.0
	start := len(klines) - period - 1
	for i := start + 1; i < len(klines); i++ {
		tr := klines[i].High - klines[i].Low
		prevClose := klines[i-1].Close
		highPrev := math.Abs(klines[i].High - prevClose)
		lowPrev := math.Abs(klines[i].Low - prevClose)
		tr = math.Max(tr, math.Max(highPrev, lowPrev))
		sum += tr
	}
	return sum / float64(period)
}

// computeMultiTFVolume computes volume ratios for 1h and 4h timeframes.
func computeMultiTFVolume(s *market.PreComputedSignals, data *market.Data) {
	for _, tf := range []struct {
		key  string
		setter func(float64)
	}{
		{"1h", func(v float64) { s.VolumeRatio1h = v }},
		{"4h", func(v float64) { s.VolumeRatio4h = v }},
	} {
		td, ok := data.TimeframeData[tf.key]
		if !ok || len(td.Klines) < 20 {
			continue
		}
		klines := td.Klines
		n := len(klines)
		sum := 0.0
		for i := n - 20; i < n; i++ {
			sum += klines[i].Volume
		}
		avg := sum / 20.0
		if avg > 0 {
			// Use last completed bar (n-2) because n-1 is the in-progress bar whose Volume may be 0
			currentVol := klines[n-1].Volume
			if currentVol == 0 && n >= 2 {
				currentVol = klines[n-2].Volume
			}
			tf.setter(currentVol / avg)
		}
	}
}

// computeOBV computes On Balance Volume trend on 15m timeframe.
func computeOBV(s *market.PreComputedSignals, data *market.Data) {
	td, ok := data.TimeframeData["15m"]
	if !ok || len(td.Klines) < 20 {
		return
	}

	klines := td.Klines
	n := len(klines)

	obv := 0.0
	obvValues := make([]float64, n)
	for i := 1; i < n; i++ {
		if klines[i].Close > klines[i-1].Close {
			obv += klines[i].Volume
		} else if klines[i].Close < klines[i-1].Close {
			obv -= klines[i].Volume
		}
		obvValues[i] = obv
	}

	// Compare last 10 bars OBV slope (n >= 20 guaranteed by guard above)
	recentOBV := obvValues[n-1]
	pastOBV := obvValues[n-10]
	diff := recentOBV - pastOBV

	if diff > 0 {
		s.OBVTrend = "rising"
	} else if diff < 0 {
		s.OBVTrend = "falling"
	} else {
		s.OBVTrend = "flat"
	}
}

// computeVWAP computes Volume Weighted Average Price on 15m and returns price/VWAP ratio.
func computeVWAP(s *market.PreComputedSignals, data *market.Data) {
	td, ok := data.TimeframeData["15m"]
	if !ok || len(td.Klines) < 20 {
		return
	}

	klines := td.Klines
	n := len(klines)

	// Use last 20 bars for VWAP
	totalVP := 0.0
	totalV := 0.0
	start := n - 20
	for i := start; i < n; i++ {
		typical := (klines[i].High + klines[i].Low + klines[i].Close) / 3.0
		totalVP += typical * klines[i].Volume
		totalV += klines[i].Volume
	}

	if totalV <= 0 || data.CurrentPrice <= 0 {
		return
	}

	vwap := totalVP / totalV
	s.VWAPRatio = data.CurrentPrice / vwap
}

// computeRSIDivergence detects RSI bullish/bearish divergence on 15m.
// Splits last 20 bars into two halves and compares the extreme of the latter half against the former.
func computeRSIDivergence(s *market.PreComputedSignals, data *market.Data) {
	td, ok := data.TimeframeData["15m"]
	if !ok || len(td.Klines) < 30 || len(td.RSI7Values) < 30 {
		return
	}

	klines := td.Klines
	rsi := td.RSI7Values
	// RSI7Values[i] corresponds to klines[i+offset] where offset = len(klines)-len(rsi).
	// This works for both full series (offset=7 when start=0) and sliced series (offset=0 when start>=7).
	offset := len(klines) - len(rsi)
	if offset < 0 {
		offset = 0
	}
	n := len(rsi)
	if n < 20 {
		return
	}

	// Bullish divergence: later 10 bars make a lower low, but RSI is higher than at the earlier low
	priceLow1, rsiLow1 := math.MaxFloat64, 0.0
	for i := n - 20; i < n-10; i++ {
		kIdx := i + offset
		if kIdx < len(klines) && klines[kIdx].Close < priceLow1 {
			priceLow1 = klines[kIdx].Close
			rsiLow1 = rsi[i]
		}
	}
	priceLow2, rsiLow2 := math.MaxFloat64, 0.0
	for i := n - 10; i < n; i++ {
		kIdx := i + offset
		if kIdx < len(klines) && klines[kIdx].Close < priceLow2 {
			priceLow2 = klines[kIdx].Close
			rsiLow2 = rsi[i]
		}
	}
	if priceLow2 < priceLow1 && rsiLow2 > rsiLow1 {
		s.RSIBullishDiv = true
	}

	// Bearish divergence: later 10 bars make a higher high, but RSI is lower than at the earlier high
	priceHigh1, rsiHigh1 := -math.MaxFloat64, 0.0
	for i := n - 20; i < n-10; i++ {
		kIdx := i + offset
		if kIdx < len(klines) && klines[kIdx].Close > priceHigh1 {
			priceHigh1 = klines[kIdx].Close
			rsiHigh1 = rsi[i]
		}
	}
	priceHigh2, rsiHigh2 := -math.MaxFloat64, 0.0
	for i := n - 10; i < n; i++ {
		kIdx := i + offset
		if kIdx < len(klines) && klines[kIdx].Close > priceHigh2 {
			priceHigh2 = klines[kIdx].Close
			rsiHigh2 = rsi[i]
		}
	}
	if priceHigh2 > priceHigh1 && rsiHigh2 < rsiHigh1 {
		s.RSIBearishDiv = true
	}
}

// computeBTCCorrelation computes Pearson correlation of symbol vs BTC over last 20 bars of 1h.
// btcData must have its 1h klines populated.
func computeBTCCorrelation(s *market.PreComputedSignals, data *market.Data, btcData *market.Data) {
	if btcData == nil {
		return
	}

	td, ok := data.TimeframeData["1h"]
	if !ok || len(td.Klines) < 20 {
		return
	}
	btcTD, ok := btcData.TimeframeData["1h"]
	if !ok || len(btcTD.Klines) < 20 {
		return
	}

	// Use min length
	n := 20
	if len(td.Klines) < n || len(btcTD.Klines) < n {
		return
	}

	// Calculate returns (percentage change)
	symReturns := make([]float64, n-1)
	btcReturns := make([]float64, n-1)
	symK := td.Klines[len(td.Klines)-n:]
	btcK := btcTD.Klines[len(btcTD.Klines)-n:]

	for i := 1; i < n; i++ {
		if symK[i-1].Close > 0 {
			symReturns[i-1] = (symK[i].Close - symK[i-1].Close) / symK[i-1].Close
		}
		if btcK[i-1].Close > 0 {
			btcReturns[i-1] = (btcK[i].Close - btcK[i-1].Close) / btcK[i-1].Close
		}
	}

	s.BTCCorrelation = pearsonCorrelation(symReturns, btcReturns)
}

func pearsonCorrelation(x, y []float64) float64 {
	n := len(x)
	if n == 0 || n != len(y) {
		return 0
	}

	sumX, sumY, sumXY, sumX2, sumY2 := 0.0, 0.0, 0.0, 0.0, 0.0
	for i := 0; i < n; i++ {
		sumX += x[i]
		sumY += y[i]
		sumXY += x[i] * y[i]
		sumX2 += x[i] * x[i]
		sumY2 += y[i] * y[i]
	}

	denom := math.Sqrt((float64(n)*sumX2 - sumX*sumX) * (float64(n)*sumY2 - sumY*sumY))
	if denom == 0 {
		return 0
	}
	return (float64(n)*sumXY - sumX*sumY) / denom
}

// computeRSIDivergenceAlert detects imminent RSI divergence by comparing current bar
// against the extreme of the prior 20 bars on 15m.
func computeRSIDivergenceAlert(s *market.PreComputedSignals, data *market.Data) {
	td, ok := data.TimeframeData["15m"]
	if !ok || len(td.Klines) < 22 || len(td.RSI7Values) < 22 {
		return
	}

	klines := td.Klines
	rsi := td.RSI7Values
	// RSI7Values[i] corresponds to klines[i+offset] where offset = len(klines)-len(rsi).
	offset := len(klines) - len(rsi)
	if offset < 0 {
		offset = 0
	}
	n := len(rsi)
	if n < 22 {
		return
	}

	// Bottom divergence alert: current price breaks below prior 20-bar low,
	// but current RSI is above the RSI at that prior low.
	minClose := math.MaxFloat64
	rsiAtMinClose := 0.0
	for i := n - 21; i < n-1; i++ {
		kIdx := i + offset
		if kIdx < len(klines) && klines[kIdx].Close < minClose {
			minClose = klines[kIdx].Close
			rsiAtMinClose = rsi[i]
		}
	}
	currentClose := klines[n-1+offset].Close
	currentRSI := rsi[n-1]
	if currentClose < minClose && currentRSI > rsiAtMinClose {
		s.RSIDivergenceAlert = "底背离预警"
		return
	}

	// Top divergence alert: current price breaks above prior 20-bar high,
	// but current RSI is below the RSI at that prior high.
	maxClose := -math.MaxFloat64
	rsiAtMaxClose := 0.0
	for i := n - 21; i < n-1; i++ {
		kIdx := i + offset
		if kIdx < len(klines) && klines[kIdx].Close > maxClose {
			maxClose = klines[kIdx].Close
			rsiAtMaxClose = rsi[i]
		}
	}
	if currentClose > maxClose && currentRSI < rsiAtMaxClose {
		s.RSIDivergenceAlert = "顶背离预警"
		return
	}

	s.RSIDivergenceAlert = "无"
}

// calculatePercentile returns the percentile of current value within values (0~1).
func calculatePercentile(values []float64, current float64) float64 {
	if len(values) == 0 {
		return 0.5
	}
	count := 0
	for _, v := range values {
		if v < current {
			count++
		}
	}
	return float64(count) / float64(len(values))
}

// lastValue returns the last element of a float64 slice, or 0 if empty.
func lastValue(vals []float64) float64 {
	if len(vals) == 0 {
		return 0
	}
	return vals[len(vals)-1]
}

// formatKlines returns the last n klines formatted as a slice of maps for debug output.
func formatKlines(klines []market.KlineBar, n int) []map[string]interface{} {
	if len(klines) == 0 {
		return nil
	}
	start := len(klines) - n
	if start < 0 {
		start = 0
	}
	var out []map[string]interface{}
	for _, k := range klines[start:] {
		out = append(out, map[string]interface{}{
			"time":   time.Unix(k.Time/1000, 0).UTC().Format("2006-01-02 15:04:05"),
			"open":   k.Open,
			"high":   k.High,
			"low":    k.Low,
			"close":  k.Close,
			"volume": k.Volume,
		})
	}
	return out
}

// formatAlignedRSI aligns RSI values with their corresponding kline bars and returns
// a slice of maps showing the paired close price and RSI for the last n bars.
func formatAlignedRSI(klines []market.KlineBar, rsi []float64, n int) []map[string]interface{} {
	if len(klines) == 0 || len(rsi) == 0 {
		return nil
	}
	offset := len(klines) - len(rsi)
	if offset < 0 {
		offset = 0
	}
	start := len(klines) - n
	if start < offset {
		start = offset
	}
	var out []map[string]interface{}
	for i := start; i < len(klines); i++ {
		rsiIdx := i - offset
		rsiVal := 0.0
		if rsiIdx >= 0 && rsiIdx < len(rsi) {
			rsiVal = rsi[rsiIdx]
		}
		out = append(out, map[string]interface{}{
			"time":  time.Unix(klines[i].Time/1000, 0).UTC().Format("2006-01-02 15:04:05"),
			"close": klines[i].Close,
			"rsi":   fmt.Sprintf("%.2f", rsiVal),
		})
	}
	return out
}
