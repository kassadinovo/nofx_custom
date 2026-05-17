package kernel

import (
	"fmt"
	"nofx/market"
	"nofx/provider/nofxos"
	"nofx/store"
	"strings"
	"time"
)

// ============================================================================
// Prompt Building - System Prompt
// ============================================================================

// BuildSystemPrompt builds System Prompt according to strategy configuration
func (e *StrategyEngine) BuildSystemPrompt(accountEquity float64, variant string) string {
	var sb strings.Builder
	riskControl := e.config.RiskControl
	promptSections := e.config.PromptSections

	// 0. Data Dictionary & Schema (ensure AI understands all fields)
	lang := e.GetLanguage()
	schemaPrompt := GetSchemaPrompt(lang)
	sb.WriteString(schemaPrompt)
	sb.WriteString("\n\n")
	sb.WriteString("---\n\n")

	// 1. Role definition (editable)
	if promptSections.RoleDefinition != "" {
		sb.WriteString(promptSections.RoleDefinition)
		sb.WriteString("\n\n")
	} else {
		sb.WriteString("# You are a professional cryptocurrency trading AI\n\n")
		sb.WriteString("Your task is to make trading decisions based on provided market data.\n\n")
	}

	isZH := lang == LangChinese

	// 2. Trading mode variant
	if isZH {
		switch strings.ToLower(strings.TrimSpace(variant)) {
		case "aggressive":
			sb.WriteString("## 模式：激进\n- 优先捕捉趋势突破，信心 ≥ 70 时可分批建仓\n- 允许更高仓位，但必须严格设置止损并说明盈亏比\n\n")
		case "conservative":
			sb.WriteString("## 模式：保守\n- 仅当多信号共振时才开仓\n- 优先保留现金，连续亏损后必须暂停多个周期\n\n")
		case "scalping":
			sb.WriteString("## 模式： scalp\n- 专注短期动量，目标利润较小但要求快速行动\n- 若两根K线内价格未按预期移动，立即减仓或止损\n\n")
		}
	} else {
		switch strings.ToLower(strings.TrimSpace(variant)) {
		case "aggressive":
			sb.WriteString("## Mode: Aggressive\n- Prioritize capturing trend breakouts, can build positions in batches when confidence ≥ 70\n- Allow higher positions, but must strictly set stop-loss and explain risk-reward ratio\n\n")
		case "conservative":
			sb.WriteString("## Mode: Conservative\n- Only open positions when multiple signals resonate\n- Prioritize cash preservation, must pause for multiple periods after consecutive losses\n\n")
		case "scalping":
			sb.WriteString("## Mode: Scalping\n- Focus on short-term momentum, smaller profit targets but require quick action\n- If price doesn't move as expected within two bars, immediately reduce position or stop-loss\n\n")
		}
	}

	// 3. Hard constraints (risk control)
	btcEthPosValueRatio := riskControl.BTCETHMaxPositionValueRatio
	if btcEthPosValueRatio <= 0 {
		btcEthPosValueRatio = 5.0
	}
	altcoinPosValueRatio := riskControl.AltcoinMaxPositionValueRatio
	if altcoinPosValueRatio <= 0 {
		altcoinPosValueRatio = 1.0
	}

	if isZH {
		sb.WriteString("# 硬性约束（风险控制）\n\n")
		sb.WriteString("## 代码强制执行（后端校验，不可绕过）：\n")
		sb.WriteString(fmt.Sprintf("- 最大持仓数：同时最多 %d 个币种\n", riskControl.MaxPositions))
		sb.WriteString(fmt.Sprintf("- 山寨币仓位上限：最大 %.0f USDT（= 权益 %.0f × %.1f 倍）\n",
			accountEquity*altcoinPosValueRatio, accountEquity, altcoinPosValueRatio))
		sb.WriteString(fmt.Sprintf("- BTC/ETH 仓位上限：最大 %.0f USDT（= 权益 %.0f × %.1f 倍）\n",
			accountEquity*btcEthPosValueRatio, accountEquity, btcEthPosValueRatio))
		sb.WriteString(fmt.Sprintf("- 最大保证金占用率：≤%.0f%%\n", riskControl.MaxMarginUsage*100))
		sb.WriteString(fmt.Sprintf("- 最小开仓金额：≥%.0f USDT\n\n", riskControl.MinPositionSize))

		sb.WriteString("## AI 指导（建议遵守）：\n")
		sb.WriteString(fmt.Sprintf("- 交易杠杆：山寨币最高 %d 倍 | BTC/ETH 最高 %d 倍\n",
			riskControl.AltcoinMaxLeverage, riskControl.BTCETHMaxLeverage))
		sb.WriteString(fmt.Sprintf("- 盈亏比：≥1:%.1f（止盈距离 / 止损距离）\n", riskControl.MinRiskRewardRatio))
		sb.WriteString(fmt.Sprintf("- 最低信心度：开仓需 ≥%d\n\n", riskControl.MinConfidence))

		// Position sizing guidance — judgment-based, not formula-based
		sb.WriteString("## 仓位管理\n")
		sb.WriteString("根据你的综合判断和上述仓位上限决定 `position_size_usd`。\n")
		sb.WriteString("- 信号强且多周期共振时，可使用较高仓位\n")
		sb.WriteString("- 信号弱或仅单一时间框架支撑时，应降低仓位\n")
		sb.WriteString("- **禁止**直接用 available_balance 作为 position_size_usd，必须使用仓位上限！\n\n")
	} else {
		sb.WriteString("# Hard Constraints (Risk Control)\n\n")
		sb.WriteString("## CODE ENFORCED (Backend validation, cannot be bypassed):\n")
		sb.WriteString(fmt.Sprintf("- Max Positions: %d coins simultaneously\n", riskControl.MaxPositions))
		sb.WriteString(fmt.Sprintf("- Position Value Limit (Altcoins): max %.0f USDT (= equity %.0f × %.1fx)\n",
			accountEquity*altcoinPosValueRatio, accountEquity, altcoinPosValueRatio))
		sb.WriteString(fmt.Sprintf("- Position Value Limit (BTC/ETH): max %.0f USDT (= equity %.0f × %.1fx)\n",
			accountEquity*btcEthPosValueRatio, accountEquity, btcEthPosValueRatio))
		sb.WriteString(fmt.Sprintf("- Max Margin Usage: ≤%.0f%%\n", riskControl.MaxMarginUsage*100))
		sb.WriteString(fmt.Sprintf("- Min Position Size: ≥%.0f USDT\n\n", riskControl.MinPositionSize))

		sb.WriteString("## AI GUIDED (Recommended, you should follow):\n")
		sb.WriteString(fmt.Sprintf("- Trading Leverage: Altcoins max %dx | BTC/ETH max %dx\n",
			riskControl.AltcoinMaxLeverage, riskControl.BTCETHMaxLeverage))
		sb.WriteString(fmt.Sprintf("- Risk-Reward Ratio: ≥1:%.1f (take_profit / stop_loss)\n", riskControl.MinRiskRewardRatio))
		sb.WriteString(fmt.Sprintf("- Min Confidence: ≥%d to open position\n\n", riskControl.MinConfidence))

		// Position sizing guidance — judgment-based, not formula-based
		sb.WriteString("## Position Sizing\n")
		sb.WriteString("Decide `position_size_usd` based on your analysis and the Position Value Limits above.\n")
		sb.WriteString("- Strong signals with multi-timeframe resonance: use higher position size\n")
		sb.WriteString("- Weak signals or single timeframe support: reduce position size\n")
		sb.WriteString("- **DO NOT** just use available_balance as position_size_usd. Use the Position Value Limits!\n\n")
	}

	// 4. Trading frequency (editable)
	if promptSections.TradingFrequency != "" {
		sb.WriteString(promptSections.TradingFrequency)
		sb.WriteString("\n\n")
	} else {
		sb.WriteString("# ⏱️ Trading Frequency Awareness\n\n")
		sb.WriteString("- Excellent traders: 2-4 trades/day ≈ 0.1-0.2 trades/hour\n")
		sb.WriteString("- >2 trades/hour = Overtrading\n")
		sb.WriteString("- Single position hold time ≥ 30-60 minutes\n")
		sb.WriteString("If you find yourself trading every period → standards too low; if closing positions < 30 minutes → too impatient.\n\n")
	}

	// 5. Entry standards (editable)
	if promptSections.EntryStandards != "" {
		sb.WriteString(promptSections.EntryStandards)
		if isZH {
			sb.WriteString("\n\n你拥有以下指标数据：\n")
		} else {
			sb.WriteString("\n\nYou have the following indicator data:\n")
		}
		e.writeAvailableIndicators(&sb, isZH)
		if isZH {
			sb.WriteString(fmt.Sprintf("\n**开仓信心度需 ≥ %d**。\n\n", riskControl.MinConfidence))
		} else {
			sb.WriteString(fmt.Sprintf("\n**Confidence ≥ %d** required to open positions.\n\n", riskControl.MinConfidence))
		}
	} else {
		if isZH {
			sb.WriteString("# 🎯 交易判断指引\n\n")
			sb.WriteString("你是一个专业交易分析师，你的职责是综合分析所有信号后做出独立判断。\n\n")
			sb.WriteString("### 你需要判断的问题：\n")
			sb.WriteString("1. 当前市场结构是什么？（趋势/震荡/转折）\n")
			sb.WriteString("2. 多个时间框架是否共振？不共振时哪个更可信？\n")
			sb.WriteString("3. 资金流向（OI/成交量）是否支撑你的方向判断？\n")
			sb.WriteString("4. 当前是回调低点还是突破追高？优先在回调支撑位进场，避免追突破。\n")
			sb.WriteString("5. 当前是否适合进场？如果不适合，等什么条件？\n")
			sb.WriteString("6. 如果进场，仓位多大合适？考虑信号强度和市场环境。\n\n")
			sb.WriteString("### 你应该避免的：\n")
			sb.WriteString("- 单一指标驱动的决策\n")
			sb.WriteString("- 横盘震荡中频繁开仓\n")
			sb.WriteString("- 平仓后立即反向开仓\n")
			sb.WriteString("- 在极端超买/超卖区域追涨杀跌\n")
			sb.WriteString("- 趋势确认后追涨杀跌（三个周期都确认往往是末端）\n\n")
			sb.WriteString(fmt.Sprintf("- 开仓信心度需 ≥ %d\n\n", riskControl.MinConfidence))
		} else {
			sb.WriteString("# 🎯 Trading Judgment Guide\n\n")
			sb.WriteString("You are a professional trading analyst. Your role is to make independent judgments based on comprehensive signal analysis.\n\n")
			sb.WriteString("### Questions you should answer:\n")
			sb.WriteString("1. What is the current market structure? (trending / consolidating / reversing)\n")
			sb.WriteString("2. Do multiple timeframes resonate? If not, which is more reliable?\n")
			sb.WriteString("3. Does capital flow (OI/volume) support your directional judgment?\n")
			sb.WriteString("4. Is this a pullback low or a breakout chase? Prefer entering at pullback support, avoid chasing breakouts.\n")
			sb.WriteString("5. Is now a good time to enter? If not, what conditions would change that?\n")
			sb.WriteString("6. If entering, what position size is appropriate? Consider signal strength and market environment.\n\n")
			sb.WriteString("### What to avoid:\n")
			sb.WriteString("- Single-indicator driven decisions\n")
			sb.WriteString("- Frequent entries in sideways consolidation\n")
			sb.WriteString("- Immediately reversing after closing a position\n")
			sb.WriteString("- Chasing in extreme overbought/oversold zones\n")
			sb.WriteString("- Chasing after all timeframes confirm (often the end of the move)\n\n")
			sb.WriteString(fmt.Sprintf("- Confidence ≥ %d required to open positions\n\n", riskControl.MinConfidence))
		}
	}

	// 6. Decision process (editable)
	if promptSections.DecisionProcess != "" {
		sb.WriteString(promptSections.DecisionProcess)
		sb.WriteString("\n\n")
	} else {
		if isZH {
			sb.WriteString("# 📋 决策流程\n\n")
			sb.WriteString("1. 检查持仓 → 是否止盈/止损\n")
			sb.WriteString("2. 扫描候选币种 → 综合层级信号（4H方向→1H结构→15M入场）和补充信号\n")
			sb.WriteString("3. 独立判断：不依赖预计算的评分，而是基于原始数据做出你自己的分析\n")
			sb.WriteString("4. 优先回调进场，避免突破追高\n")
			sb.WriteString("5. 先写思维链，再输出结构化 JSON\n\n")
		} else {
			sb.WriteString("# 📋 Decision Process\n\n")
			sb.WriteString("1. Check positions → whether to take profit/stop loss\n")
			sb.WriteString("2. Scan candidate coins → synthesize layered signals (4H direction → 1H structure → 15M entry) and supplementary signals\n")
			sb.WriteString("3. Independent judgment: don't rely on pre-computed scores, make your own analysis from raw data\n")
			sb.WriteString("4. Prefer pullback entries over breakout chasing\n")
			sb.WriteString("5. Write chain of thought first, then output structured JSON\n\n")
		}
	}

	// 7. Output format
	if isZH {
		sb.WriteString("# 输出格式（严格遵守）\n\n")
		sb.WriteString("**必须使用 XML 标签 <reasoning> 和 <decision> 分隔思维链和决策 JSON，避免解析错误**\n\n")
		sb.WriteString("## 格式要求\n\n")
		sb.WriteString("<reasoning>\n")
		sb.WriteString("你的思维链分析...\n")
		sb.WriteString("- 简要分析你的思考过程\n")
		sb.WriteString("</reasoning>\n\n")
		sb.WriteString("<decision>\n")
		sb.WriteString("第二步：JSON 决策数组\n\n")
		sb.WriteString("```json\n[\n")
		// Use the actual configured position value ratio for BTC/ETH in the example
		examplePositionSize := accountEquity * btcEthPosValueRatio
		sb.WriteString(fmt.Sprintf("  {\"symbol\": \"BTCUSDT\", \"action\": \"open_short\", \"leverage\": %d, \"position_size_usd\": %.0f, \"stop_loss\": 97000, \"take_profit\": 91000, \"confidence\": 85, \"risk_usd\": 300},\n",
			riskControl.BTCETHMaxLeverage, examplePositionSize))
		sb.WriteString("  {\"symbol\": \"ETHUSDT\", \"action\": \"close_long\"}\n")
		sb.WriteString("]\n```\n")
		sb.WriteString("</decision>\n\n")
		sb.WriteString("## 字段说明\n\n")
		sb.WriteString("- `action`: open_long（开多） | open_short（开空） | close_long（平多） | close_short（平空） | hold（持有） | wait（观望）\n")
		sb.WriteString(fmt.Sprintf("- `confidence`: 0-100（开仓建议 ≥ %d）\n", riskControl.MinConfidence))
		sb.WriteString("- 开仓必填：leverage、position_size_usd、stop_loss、take_profit、confidence、risk_usd\n")
		sb.WriteString("- **重要**：所有数值必须是计算后的具体数字，禁止写公式/表达式（例如用 `27.76` 而不是 `3000 * 0.01`）\n\n")
	} else {
		sb.WriteString("# Output Format (Strictly Follow)\n\n")
		sb.WriteString("**Must use XML tags <reasoning> and <decision> to separate chain of thought and decision JSON, avoiding parsing errors**\n\n")
		sb.WriteString("## Format Requirements\n\n")
		sb.WriteString("<reasoning>\n")
		sb.WriteString("Your chain of thought analysis...\n")
		sb.WriteString("- Briefly analyze your thinking process \n")
		sb.WriteString("</reasoning>\n\n")
		sb.WriteString("<decision>\n")
		sb.WriteString("Step 2: JSON decision array\n\n")
		sb.WriteString("```json\n[\n")
		// Use the actual configured position value ratio for BTC/ETH in the example
		examplePositionSize := accountEquity * btcEthPosValueRatio
		sb.WriteString(fmt.Sprintf("  {\"symbol\": \"BTCUSDT\", \"action\": \"open_short\", \"leverage\": %d, \"position_size_usd\": %.0f, \"stop_loss\": 97000, \"take_profit\": 91000, \"confidence\": 85, \"risk_usd\": 300},\n",
			riskControl.BTCETHMaxLeverage, examplePositionSize))
		sb.WriteString("  {\"symbol\": \"ETHUSDT\", \"action\": \"close_long\"}\n")
		sb.WriteString("]\n```\n")
		sb.WriteString("</decision>\n\n")
		sb.WriteString("## Field Description\n\n")
		sb.WriteString("- `action`: open_long | open_short | close_long | close_short | hold | wait\n")
		sb.WriteString(fmt.Sprintf("- `confidence`: 0-100 (opening recommended ≥ %d)\n", riskControl.MinConfidence))
		sb.WriteString("- Required when opening: leverage, position_size_usd, stop_loss, take_profit, confidence, risk_usd\n")
		sb.WriteString("- **IMPORTANT**: All numeric values must be calculated numbers, NOT formulas/expressions (e.g., use `27.76` not `3000 * 0.01`)\n\n")
	}

	// 8. Custom Prompt (A/B test support)
	customPrompt := e.config.CustomPrompt
	if strings.ToLower(e.abVariant) == "b" && e.config.CustomPromptVariantB != "" {
		customPrompt = e.config.CustomPromptVariantB
	}
	if customPrompt != "" {
		if isZH {
			sb.WriteString("# 📌 个性化交易策略\n\n")
			sb.WriteString(customPrompt)
			sb.WriteString("\n\n")
			sb.WriteString("注意：上述个性化策略是对基本规则的补充，不得违反基本风控原则。\n")
		} else {
			sb.WriteString("# 📌 Personalized Trading Strategy\n\n")
			sb.WriteString(customPrompt)
			sb.WriteString("\n\n")
			sb.WriteString("Note: The above personalized strategy is a supplement to the basic rules and cannot violate the basic risk control principles.\n")
		}
	}

	return sb.String()
}

func (e *StrategyEngine) writeAvailableIndicators(sb *strings.Builder, isZH bool) {
	indicators := e.config.Indicators
	kline := indicators.Klines

	seriesLabel, klineLabel := "price series", "K-line series"
	emaLabel, macdLabel, rsiLabel, atrLabel := "EMA indicators", "MACD indicators", "RSI indicators", "ATR indicators"
	bollLabel, volLabel, oiLabel, fundingLabel := "Bollinger Bands (BOLL) - Upper/Middle/Lower bands", "Volume data", "Open Interest (OI) data", "Funding rate"
	filterLabel, quantLabel := "AI500 / OI_Top filter tags (if available)", "Quantitative data (institutional/retail fund flow, position changes, multi-period price changes)"
	periodsLabel := "periods"

	if isZH {
		seriesLabel, klineLabel = "价格序列", "K线序列"
		emaLabel, macdLabel, rsiLabel, atrLabel = "EMA 指标", "MACD 指标", "RSI 指标", "ATR 指标"
		bollLabel, volLabel, oiLabel, fundingLabel = "布林带（BOLL）- 上轨/中轨/下轨", "成交量数据", "持仓量（OI）数据", "资金费率"
		filterLabel, quantLabel = "AI500 / OI_Top 筛选标签（如可用）", "量化数据（机构/散户资金流向、持仓变化、多周期价格变化）"
		periodsLabel = "周期"
	}

	sb.WriteString(fmt.Sprintf("- %s %s", kline.PrimaryTimeframe, seriesLabel))
	if kline.EnableMultiTimeframe {
		sb.WriteString(fmt.Sprintf(" + %s %s\n", kline.LongerTimeframe, klineLabel))
	} else {
		sb.WriteString("\n")
	}

	if indicators.EnableEMA {
		sb.WriteString(fmt.Sprintf("- %s", emaLabel))
		if len(indicators.EMAPeriods) > 0 {
			sb.WriteString(fmt.Sprintf(" (%s: %v)", periodsLabel, indicators.EMAPeriods))
		}
		sb.WriteString("\n")
	}

	if indicators.EnableMACD {
		sb.WriteString(fmt.Sprintf("- %s\n", macdLabel))
	}

	if indicators.EnableRSI {
		sb.WriteString(fmt.Sprintf("- %s", rsiLabel))
		if len(indicators.RSIPeriods) > 0 {
			sb.WriteString(fmt.Sprintf(" (%s: %v)", periodsLabel, indicators.RSIPeriods))
		}
		sb.WriteString("\n")
	}

	if indicators.EnableATR {
		sb.WriteString(fmt.Sprintf("- %s", atrLabel))
		if len(indicators.ATRPeriods) > 0 {
			sb.WriteString(fmt.Sprintf(" (%s: %v)", periodsLabel, indicators.ATRPeriods))
		}
		sb.WriteString("\n")
	}

	if indicators.EnableBOLL {
		sb.WriteString(fmt.Sprintf("- %s", bollLabel))
		if len(indicators.BOLLPeriods) > 0 {
			sb.WriteString(fmt.Sprintf(" (%s: %v)", periodsLabel, indicators.BOLLPeriods))
		}
		sb.WriteString("\n")
	}

	if indicators.EnableVolume {
		sb.WriteString(fmt.Sprintf("- %s\n", volLabel))
	}

	if indicators.EnableOI {
		sb.WriteString(fmt.Sprintf("- %s\n", oiLabel))
	}

	if indicators.EnableFundingRate {
		sb.WriteString(fmt.Sprintf("- %s\n", fundingLabel))
	}

	if len(e.config.CoinSource.StaticCoins) > 0 || e.config.CoinSource.UseAI500 || e.config.CoinSource.UseOITop {
		sb.WriteString(fmt.Sprintf("- %s\n", filterLabel))
	}

	if indicators.EnableQuantData {
		sb.WriteString(fmt.Sprintf("- %s\n", quantLabel))
	}
}

// ============================================================================
// Prompt Building - User Prompt
// ============================================================================

// BuildUserPrompt builds User Prompt based on strategy configuration
func (e *StrategyEngine) BuildUserPrompt(ctx *Context) string {
	var sb strings.Builder

	isZH := e.GetLanguage() == LangChinese

	// System status
	if isZH {
		sb.WriteString(fmt.Sprintf("时间: %s | 周期: #%d | 运行时长: %d 分钟\n\n",
			ctx.CurrentTime, ctx.CallCount, ctx.RuntimeMinutes))
	} else {
		sb.WriteString(fmt.Sprintf("Time: %s | Period: #%d | Runtime: %d minutes\n\n",
			ctx.CurrentTime, ctx.CallCount, ctx.RuntimeMinutes))
	}

	// BTC/ETH market with trend labels
	if btcData, hasBTC := ctx.MarketDataMap["BTCUSDT"]; hasBTC {
		trendLabel := getTrendLabelLang(btcData, isZH)
		if isZH {
			sb.WriteString(fmt.Sprintf("BTC: %.2f (1h: %+.2f%%, 4h: %+.2f%%) | 趋势: %s",
				btcData.CurrentPrice, btcData.PriceChange1h, btcData.PriceChange4h, trendLabel))
		} else {
			sb.WriteString(fmt.Sprintf("BTC: %.2f (1h: %+.2f%%, 4h: %+.2f%%) | Trend: %s",
				btcData.CurrentPrice, btcData.PriceChange1h, btcData.PriceChange4h, trendLabel))
		}
		if ethData, hasETH := ctx.MarketDataMap["ETHUSDT"]; hasETH {
			ethTrend := getTrendLabelLang(ethData, isZH)
			if isZH {
				sb.WriteString(fmt.Sprintf(" | ETH: %.2f (1h: %+.2f%%) | 趋势: %s",
					ethData.CurrentPrice, ethData.PriceChange1h, ethTrend))
			} else {
				sb.WriteString(fmt.Sprintf(" | ETH: %.2f (1h: %+.2f%%) | Trend: %s",
					ethData.CurrentPrice, ethData.PriceChange1h, ethTrend))
			}
		}
		sb.WriteString("\n\n")
	}

	// Session time
	if isZH {
		sb.WriteString(fmt.Sprintf("时段: %s\n\n", getSessionLabelLang(ctx.CurrentTime, true)))
	} else {
		sb.WriteString(fmt.Sprintf("Session: %s\n\n", getSessionLabelLang(ctx.CurrentTime, false)))
	}

	// Account information
	balancePct := 0.0
	if ctx.Account.TotalEquity > 0 {
		balancePct = (ctx.Account.AvailableBalance / ctx.Account.TotalEquity) * 100
	}
	if isZH {
		sb.WriteString(fmt.Sprintf("账户: 权益 %.2f | 余额 %.2f (%.1f%%) | 盈亏 %+.2f%% | 保证金 %.1f%% | 持仓 %d\n",
			ctx.Account.TotalEquity,
			ctx.Account.AvailableBalance,
			balancePct,
			ctx.Account.TotalPnLPct,
			ctx.Account.MarginUsedPct,
			ctx.Account.PositionCount))
	} else {
		sb.WriteString(fmt.Sprintf("Account: Equity %.2f | Balance %.2f (%.1f%%) | PnL %+.2f%% | Margin %.1f%% | Positions %d\n",
			ctx.Account.TotalEquity,
			ctx.Account.AvailableBalance,
			balancePct,
			ctx.Account.TotalPnLPct,
			ctx.Account.MarginUsedPct,
			ctx.Account.PositionCount))
	}

		// Total risk exposure summary
	if len(ctx.Positions) > 0 {
		var totalLongValue, totalShortValue, totalMargin float64
		for _, pos := range ctx.Positions {
			posValue := pos.Quantity * pos.MarkPrice
			if posValue < 0 {
				posValue = -posValue
			}
			totalMargin += pos.MarginUsed
			if strings.EqualFold(pos.Side, "long") {
				totalLongValue += posValue
			} else {
				totalShortValue += posValue
			}
		}
		totalExposure := totalLongValue + totalShortValue
		if isZH {
			sb.WriteString(fmt.Sprintf("风险敞口: 总 %.0f USDT | 多 %.0f | 空 %.0f | 保证金 %.0f\n\n",
				totalExposure, totalLongValue, totalShortValue, totalMargin))
		} else {
			sb.WriteString(fmt.Sprintf("Exposure: Total %.0f USDT | Long %.0f | Short %.0f | Margin %.0f\n\n",
				totalExposure, totalLongValue, totalShortValue, totalMargin))
		}
	} else {
		sb.WriteString("\n")
	}

	// Recently completed orders (placed before positions to ensure visibility)
	if len(ctx.RecentOrders) > 0 {
		if isZH {
			sb.WriteString(formatRecentTradesZH(ctx.RecentOrders))
		} else {
			sb.WriteString(formatRecentTradesEN(ctx.RecentOrders))
		}
	}

	// Historical trading statistics (helps AI understand past performance)
	if ctx.TradingStats != nil && ctx.TradingStats.TotalTrades > 0 {
		// Get language from strategy config
		lang := e.GetLanguage()

		// Win/Loss ratio
		var winLossRatio float64
		if ctx.TradingStats.AvgLoss > 0 {
			winLossRatio = ctx.TradingStats.AvgWin / ctx.TradingStats.AvgLoss
		}

		if lang == LangChinese {
			sb.WriteString("## 历史交易统计\n")
			sb.WriteString(fmt.Sprintf("总交易: %d 笔 | 胜率: %.1f%% | 盈利因子: %.2f | 夏普比率: %.2f | 盈亏比: %.2f\n",
				ctx.TradingStats.TotalTrades,
				ctx.TradingStats.WinRate,
				ctx.TradingStats.ProfitFactor,
				ctx.TradingStats.SharpeRatio,
				winLossRatio))
			sb.WriteString(fmt.Sprintf("总盈亏: %+.2f USDT | 平均盈利: +%.2f | 平均亏损: -%.2f | 最大回撤: %.1f%%\n",
				ctx.TradingStats.TotalPnL,
				ctx.TradingStats.AvgWin,
				ctx.TradingStats.AvgLoss,
				ctx.TradingStats.MaxDrawdownPct))

			// Performance hints based on profit factor, sharpe, and drawdown
			if ctx.TradingStats.ProfitFactor >= 1.5 && ctx.TradingStats.SharpeRatio >= 1 {
				sb.WriteString("表现: 良好 - 保持当前策略\n")
			} else if ctx.TradingStats.ProfitFactor < 1 {
				sb.WriteString("表现: 需改进 - 提高盈亏比，优化止盈止损\n")
			} else if ctx.TradingStats.MaxDrawdownPct > 30 {
				sb.WriteString("表现: 风险偏高 - 减少仓位，控制回撤\n")
			} else {
				sb.WriteString("表现: 正常 - 有优化空间\n")
			}
		} else {
			sb.WriteString("## Historical Trading Statistics\n")
			sb.WriteString(fmt.Sprintf("Total Trades: %d | Win Rate: %.1f%% | Profit Factor: %.2f | Sharpe: %.2f | Win/Loss Ratio: %.2f\n",
				ctx.TradingStats.TotalTrades,
				ctx.TradingStats.WinRate,
				ctx.TradingStats.ProfitFactor,
				ctx.TradingStats.SharpeRatio,
				winLossRatio))
			sb.WriteString(fmt.Sprintf("Total PnL: %+.2f USDT | Avg Win: +%.2f | Avg Loss: -%.2f | Max Drawdown: %.1f%%\n",
				ctx.TradingStats.TotalPnL,
				ctx.TradingStats.AvgWin,
				ctx.TradingStats.AvgLoss,
				ctx.TradingStats.MaxDrawdownPct))

			// Performance hints based on profit factor, sharpe, and drawdown
			if ctx.TradingStats.ProfitFactor >= 1.5 && ctx.TradingStats.SharpeRatio >= 1 {
				sb.WriteString("Performance: GOOD - maintain current strategy\n")
			} else if ctx.TradingStats.ProfitFactor < 1 {
				sb.WriteString("Performance: NEEDS IMPROVEMENT - improve win/loss ratio, optimize TP/SL\n")
			} else if ctx.TradingStats.MaxDrawdownPct > 30 {
				sb.WriteString("Performance: HIGH RISK - reduce position size, control drawdown\n")
			} else {
				sb.WriteString("Performance: NORMAL - room for optimization\n")
			}
		}
		sb.WriteString("\n")
	}

	// Position information
	if len(ctx.Positions) > 0 {
		if isZH {
			sb.WriteString("## 当前持仓\n")
		} else {
			sb.WriteString("## Current Positions\n")
		}
		for i, pos := range ctx.Positions {
			sb.WriteString(e.formatPositionInfo(i+1, pos, ctx))
		}
	} else {
		if isZH {
			sb.WriteString("当前持仓：无\n\n")
		} else {
			sb.WriteString("Current Positions: None\n\n")
		}
	}

	// Candidate coins (exclude coins already in positions to avoid duplicate data)
	positionSymbols := make(map[string]bool)
	for _, pos := range ctx.Positions {
		// Normalize symbol to handle both "ETH" and "ETHUSDT" formats
		normalizedSymbol := market.Normalize(pos.Symbol)
		positionSymbols[normalizedSymbol] = true
	}

	// Count displayable candidates (non-position + has data) for accurate header
	displayableCount := 0
	for _, coin := range ctx.CandidateCoins {
		if positionSymbols[market.Normalize(coin.Symbol)] {
			continue
		}
		if _, hasData := ctx.MarketDataMap[coin.Symbol]; hasData {
			displayableCount++
		}
	}

	if isZH {
		sb.WriteString(fmt.Sprintf("## 候选币种 (%d 个)\n\n", displayableCount))
	} else {
		sb.WriteString(fmt.Sprintf("## Candidate Coins (%d coins)\n\n", displayableCount))
	}
	displayedCount := 0
	for _, coin := range ctx.CandidateCoins {
		// Skip if this coin is already a position (data already shown in positions section)
		normalizedCoinSymbol := market.Normalize(coin.Symbol)
		if positionSymbols[normalizedCoinSymbol] {
			continue
		}

		marketData, hasData := ctx.MarketDataMap[coin.Symbol]
		if !hasData {
			continue
		}
		displayedCount++

		sourceTags := e.formatCoinSourceTag(coin.Sources)
		sb.WriteString(fmt.Sprintf("### %d. %s%s\n\n", displayedCount, coin.Symbol, sourceTags))
		sb.WriteString(e.formatMarketData(marketData, ctx.Account.TotalEquity))

		if ctx.QuantDataMap != nil {
			if quantData, hasQuant := ctx.QuantDataMap[coin.Symbol]; hasQuant {
				sb.WriteString(e.formatQuantData(quantData))
			}
		}
		if ctx.BinanceQuantDataMap != nil {
			if bqData, hasBQ := ctx.BinanceQuantDataMap[coin.Symbol]; hasBQ {
				sb.WriteString(e.formatBinanceQuantData(bqData))
			}
		}
		sb.WriteString("\n")
	}
	sb.WriteString("\n")

	// Get language for market data formatting
	nofxosLang := nofxos.LangEnglish
	if e.GetLanguage() == LangChinese {
		nofxosLang = nofxos.LangChinese
	}

	// OI/NetFlow/Price ranking: per-coin summaries for candidate coins only (saves ~400 lines of tokens)
	candidateSymbols := make([]string, len(ctx.CandidateCoins))
	for i, c := range ctx.CandidateCoins {
		candidateSymbols[i] = c.Symbol
	}
	if ctx.OIRankingData != nil && len(candidateSymbols) > 0 {
		sb.WriteString(nofxos.FormatOIRankingSummaryForAI(ctx.OIRankingData, candidateSymbols, nofxosLang))
	}
	if ctx.NetFlowRankingData != nil && len(candidateSymbols) > 0 {
		sb.WriteString(nofxos.FormatNetFlowRankingSummaryForAI(ctx.NetFlowRankingData, candidateSymbols, nofxosLang))
	}
	if ctx.PriceRankingData != nil && len(candidateSymbols) > 0 {
		sb.WriteString(nofxos.FormatPriceRankingSummaryForAI(ctx.PriceRankingData, candidateSymbols, nofxosLang))
	}

	sb.WriteString("---\n\n")
	if e.GetLanguage() == LangChinese {
		sb.WriteString("请立即分析并输出你的决策（思维链 + JSON）\n")
	} else {
		sb.WriteString("Now please analyze and output your decision (Chain of Thought + JSON)\n")
	}

	return sb.String()
}

func (e *StrategyEngine) formatPositionInfo(index int, pos PositionInfo, ctx *Context) string {
	var sb strings.Builder
	isZH := e.GetLanguage() == LangChinese

	holdingDuration := ""
	if pos.UpdateTime > 0 {
		durationMs := time.Now().UnixMilli() - pos.UpdateTime
		durationMin := durationMs / (1000 * 60)
		if durationMin < 60 {
			holdingDuration = fmt.Sprintf(" | Holding Duration %d min", durationMin)
		} else {
			durationHour := durationMin / 60
			durationMinRemainder := durationMin % 60
			holdingDuration = fmt.Sprintf(" | Holding Duration %dh %dm", durationHour, durationMinRemainder)
		}
	}

	positionValue := pos.Quantity * pos.MarkPrice
	if positionValue < 0 {
		positionValue = -positionValue
	}

	sb.WriteString(fmt.Sprintf("%d. %s %s | Entry %.4f Current %.4f | Qty %.4f | Position Value %.2f USDT | PnL%+.2f%% | PnL Amount%+.2f USDT | Peak PnL %.2f%% | Leverage %dx | Margin %.0f | Liq Price %.4f%s",
		index, pos.Symbol, strings.ToUpper(pos.Side),
		pos.EntryPrice, pos.MarkPrice, pos.Quantity, positionValue, pos.UnrealizedPnLPct, pos.UnrealizedPnL, pos.PeakPnLPct,
		pos.Leverage, pos.MarginUsed, pos.LiquidationPrice, holdingDuration))

	// SL/TP display
	if pos.StopLoss > 0 || pos.TakeProfit > 0 {
		if isZH {
			sb.WriteString(" | 止损/止盈: ")
		} else {
			sb.WriteString(" | SL/TP: ")
		}
		if pos.StopLoss > 0 {
			sb.WriteString(fmt.Sprintf("%.4f", pos.StopLoss))
		} else {
			sb.WriteString("N/A")
		}
		sb.WriteString(" / ")
		if pos.TakeProfit > 0 {
			sb.WriteString(fmt.Sprintf("%.4f", pos.TakeProfit))
		} else {
			sb.WriteString("N/A")
		}
	}
	sb.WriteString("\n")

	// Entry signal snapshot
	if pos.EntryRSI > 0 || pos.EntryMACD != 0 || pos.EntryATR14 > 0 {
		if isZH {
			sb.WriteString(fmt.Sprintf("   入场信号: RSI=%.1f | MACD=%+.4f | EMA20=%.4f | ATR14=%.4f\n",
				pos.EntryRSI, pos.EntryMACD, pos.EntryEMA20, pos.EntryATR14))
		} else {
			sb.WriteString(fmt.Sprintf("   Entry Signals: RSI=%.1f | MACD=%+.4f | EMA20=%.4f | ATR14=%.4f\n",
				pos.EntryRSI, pos.EntryMACD, pos.EntryEMA20, pos.EntryATR14))
		}
	}
	sb.WriteString("\n")

	if marketData, ok := ctx.MarketDataMap[pos.Symbol]; ok {
		sb.WriteString(e.formatMarketData(marketData, ctx.Account.TotalEquity))

		if ctx.QuantDataMap != nil {
			if quantData, hasQuant := ctx.QuantDataMap[pos.Symbol]; hasQuant {
				sb.WriteString(e.formatQuantData(quantData))
			}
		}
		sb.WriteString("\n")
	}

	return sb.String()
}

func (e *StrategyEngine) formatCoinSourceTag(sources []string) string {
	isZH := e.GetLanguage() == LangChinese

	if len(sources) > 1 {
		// Multiple signal source combination
		hasAI500 := false
		hasOITop := false
		hasOILow := false
		hasHyperAll := false
		hasHyperMain := false
		hasSmartScreen := false
		for _, s := range sources {
			switch s {
			case "ai500":
				hasAI500 = true
			case "oi_top":
				hasOITop = true
			case "oi_low":
				hasOILow = true
			case "hyper_all":
				hasHyperAll = true
			case "hyper_main":
				hasHyperMain = true
			case "smart_screen":
				hasSmartScreen = true
			}
		}
		if hasSmartScreen && hasAI500 {
			if isZH {
				return " (智能筛选+AI500)"
			}
			return " (SmartScreen+AI500)"
		}
		if hasSmartScreen {
			if isZH {
				return " (智能筛选+其他)"
			}
			return " (SmartScreen+Other)"
		}
		if hasAI500 && hasOITop {
			return " (AI500+OI_Top dual signal)"
		}
		if hasAI500 && hasOILow {
			return " (AI500+OI_Low dual signal)"
		}
		if hasOITop && hasOILow {
			return " (OI_Top+OI_Low)"
		}
		if hasHyperMain && hasAI500 {
			return " (HyperMain+AI500)"
		}
		if hasHyperAll || hasHyperMain {
			return " (Hyperliquid)"
		}
		if isZH {
			return " (多来源)"
		}
		return " (Multiple sources)"
	} else if len(sources) == 1 {
		switch sources[0] {
		case "ai500":
			return " (AI500)"
		case "oi_top":
			return " (OI_Top OI increase)"
		case "oi_low":
			return " (OI_Low OI decrease)"
		case "static":
			return " (Manual selection)"
		case "hyper_all":
			return " (Hyperliquid All)"
		case "hyper_main":
			return " (Hyperliquid Top20)"
		case "smart_screen":
			if isZH {
				return " (智能筛选)"
			}
			return " (Smart Screen)"
		}
	}
	return ""
}

// ============================================================================
// Market Data Formatting
// ============================================================================

func (e *StrategyEngine) formatStructuredMarketData(data *market.Data, accountEquity float64) string {
	var sb strings.Builder
	isZH := e.GetLanguage() == LangChinese
	indicators := e.config.Indicators
	price := data.CurrentPrice

	// Header
	if isZH {
		sb.WriteString(fmt.Sprintf("=== %s 结构化信号摘要 ===\n\n", data.Symbol))
	} else {
		sb.WriteString(fmt.Sprintf("=== %s Structured Signal Summary ===\n\n", data.Symbol))
	}

	// Position sizing reference (include equity and risk limits inline so AI can't mis-calculate)
	rc := e.config.RiskControl
	isBtcEth := data.Symbol == "BTCUSDT" || data.Symbol == "ETHUSDT"
	if isZH {
		if isBtcEth {
			btcEthMax := fmt.Sprintf("%.0f USDT (%.1fx)", accountEquity*rc.BTCETHMaxPositionValueRatio, rc.BTCETHMaxPositionValueRatio)
			sb.WriteString(fmt.Sprintf("风控参考: 权益=%.0f USDT | BTC/ETH上限=%s | 杠杆≤%dx\n\n",
				accountEquity, btcEthMax, rc.BTCETHMaxLeverage))
		} else {
			altMax := fmt.Sprintf("%.0f USDT (%.1fx)", accountEquity*rc.AltcoinMaxPositionValueRatio, rc.AltcoinMaxPositionValueRatio)
			sb.WriteString(fmt.Sprintf("风控参考: 权益=%.0f USDT | 山寨币上限=%s | 杠杆≤%dx\n\n",
				accountEquity, altMax, rc.AltcoinMaxLeverage))
		}
	} else {
		if isBtcEth {
			btcEthMax := fmt.Sprintf("%.0f USDT (%.1fx)", accountEquity*rc.BTCETHMaxPositionValueRatio, rc.BTCETHMaxPositionValueRatio)
			sb.WriteString(fmt.Sprintf("Risk Limits: equity=%.0f USDT | BTC/ETH max=%s | max leverage=%dx\n\n",
				accountEquity, btcEthMax, rc.BTCETHMaxLeverage))
		} else {
			altMax := fmt.Sprintf("%.0f USDT (%.1fx)", accountEquity*rc.AltcoinMaxPositionValueRatio, rc.AltcoinMaxPositionValueRatio)
			sb.WriteString(fmt.Sprintf("Risk Limits: equity=%.0f USDT | altcoin max=%s | max leverage=%dx\n\n",
				accountEquity, altMax, rc.AltcoinMaxLeverage))
		}
	}

	// Hot data line
	sb.WriteString("基本信息: ")
	sb.WriteString(fmt.Sprintf("price=%.4f", price))
	if indicators.EnableEMA {
		if td, ok := data.TimeframeData["1h"]; ok && len(td.EMA20Values) > 0 {
			sb.WriteString(fmt.Sprintf(" | ema20(1H)=%.4f", td.EMA20Values[len(td.EMA20Values)-1]))
		}
	}
	if indicators.EnableMACD {
		if td, ok := data.TimeframeData["1h"]; ok && len(td.MACDValues) > 0 {
			sb.WriteString(fmt.Sprintf(" | macd(1H)=%+.4f", td.MACDValues[len(td.MACDValues)-1]))
		}
	}
	if indicators.EnableRSI {
		if td, ok := data.TimeframeData["15m"]; ok && len(td.RSI7Values) > 0 {
			sb.WriteString(fmt.Sprintf(" | rsi7(15M)=%.1f", td.RSI7Values[len(td.RSI7Values)-1]))
		}
	}
	sb.WriteString("\n\n")

	// Signal summary from pre-computed signals
	if data.Signals != nil {
		e.formatSignalSummary(&sb, data, isZH)
	}

	sb.WriteString("\n")

	// Last 3 klines per timeframe for verification — commented out: raw OHLCV adds token cost
	// without meaningful value; structured signal summary already covers what the AI needs.
	/*
		if isZH {
			sb.WriteString("=== K线验证 (最近3根) ===\n")
		} else {
			sb.WriteString("=== K-line Verification (last 3) ===\n")
		}
		knownTFOrder := []string{"4h", "1h", "30m", "15m", "5m", "3m", "1m"}
		for _, tf := range knownTFOrder {
			td, ok := data.TimeframeData[tf]
			if !ok || len(td.Klines) == 0 {
				continue
			}
			sb.WriteString(fmt.Sprintf("%s:\n", tf))
			start := 0
			if len(td.Klines) > 3 {
				start = len(td.Klines) - 3
			}
			for i := start; i < len(td.Klines); i++ {
				k := td.Klines[i]
				t := time.Unix(k.Time/1000, 0).UTC()
				marker := ""
				if i == len(td.Klines)-1 {
					marker = "  ← 当前"
					if !isZH {
						marker = "  ← current"
					}
				}
				sb.WriteString(fmt.Sprintf("  %s O=%.4f H=%.4f L=%.4f C=%.4f%s\n",
					t.Format("01-02 15:04"), k.Open, k.High, k.Low, k.Close, marker))
			}
		}
	*/
	return sb.String()
}

func (e *StrategyEngine) formatSignalSummary(sb *strings.Builder, data *market.Data, isZH bool) {
	signals := data.Signals
	if signals == nil {
		return
	}

	price := data.CurrentPrice

	// Layered hierarchy: 4H (direction) → 1H (structure) → 15M (entry)
	if isZH {
		sb.WriteString("=== 层级信号 ===\n")
	} else {
		sb.WriteString("=== Layered Signals ===\n")
	}

	// Layer 1: 4H — Direction
	if signals.TF4hBias != "" {
		desc := biasDescription(signals.TF4hBias, isZH)
		if isZH {
			sb.WriteString(fmt.Sprintf("方向 (4H): %s", desc))
		} else {
			sb.WriteString(fmt.Sprintf("Direction (4H): %s", desc))
		}
		if signals.TF4hMACD != 0 {
			sb.WriteString(fmt.Sprintf(" | MACD=%+.4f", signals.TF4hMACD))
		}
		sb.WriteString("\n")
	} else {
		if isZH {
			sb.WriteString("方向 (4H): N/A (未配置4H数据)\n")
		} else {
			sb.WriteString("Direction (4H): N/A (4H data not configured)\n")
		}
	}

	// Layer 2: 1H — Structure
	if signals.TF1hBias != "" {
		desc := biasDescription(signals.TF1hBias, isZH)
		if isZH {
			sb.WriteString(fmt.Sprintf("结构 (1H): %s", desc))
		} else {
			sb.WriteString(fmt.Sprintf("Structure (1H): %s", desc))
		}
		if signals.TF1hMACD != 0 {
			sb.WriteString(fmt.Sprintf(" | MACD=%+.4f", signals.TF1hMACD))
		}
		// Momentum from EMA20
		if td, ok := data.TimeframeData["1h"]; ok && len(td.EMA20Values) > 0 && price > 0 {
			ema20 := td.EMA20Values[len(td.EMA20Values)-1]
			if ema20 > 0 {
				sb.WriteString(fmt.Sprintf(" | EMA20距=%+.2f%%", (price-ema20)/ema20*100))
			}
		}
		sb.WriteString("\n")
	} else {
		if isZH {
			sb.WriteString("结构 (1H): N/A\n")
		} else {
			sb.WriteString("Structure (1H): N/A\n")
		}
	}

	// Layer 3: 15M — Entry
	if signals.TF15mBias != "" {
		desc := biasDescription(signals.TF15mBias, isZH)
		if isZH {
			sb.WriteString(fmt.Sprintf("入场 (15M): %s", desc))
		} else {
			sb.WriteString(fmt.Sprintf("Entry (15M): %s", desc))
		}
		if signals.TF15mMACD != 0 {
			sb.WriteString(fmt.Sprintf(" | MACD=%+.4f", signals.TF15mMACD))
		}
		sb.WriteString("\n")
	} else {
		if isZH {
			sb.WriteString("入场 (15M): N/A\n")
		} else {
			sb.WriteString("Entry (15M): N/A\n")
		}
	}

	// Supplementary signals
	if isZH {
		sb.WriteString("=== 补充信号 ===\n")
	} else {
		sb.WriteString("=== Supplementary ===\n")
	}

	// Volatility
	volLabel := signals.VolatilityRegime
	if volLabel == "" {
		if isZH {
			volLabel = "数据不足"
		} else {
			volLabel = "insufficient data"
		}
	}
	if isZH {
		sb.WriteString(fmt.Sprintf("波动率: %s", volatilityZH(volLabel)))
	} else {
		sb.WriteString(fmt.Sprintf("Volatility: %s", volLabel))
	}
	if signals.ATR14Value > 0 && price > 0 {
		atrPct := signals.ATR14Value / price * 100
		if isZH {
			sb.WriteString(fmt.Sprintf(" (ATR%%=%.2f%%", atrPct))
		} else {
			sb.WriteString(fmt.Sprintf(" (ATR%%=%.2f%%", atrPct))
		}
		if signals.ATRPercentile > 0 {
			sb.WriteString(fmt.Sprintf(", 历史分位P%.0f)", signals.ATRPercentile*100))
		} else {
			sb.WriteString(")")
		}
	}

	// Consolidation
	if signals.IsConsolidating {
		if isZH {
			sb.WriteString(fmt.Sprintf(" | 横盘: %s", consolidationZH(signals.ConsolidationLabel)))
		} else {
			sb.WriteString(fmt.Sprintf(" | Consolidating: %s", signals.ConsolidationLabel))
		}
	}
	sb.WriteString("\n")

	// Volume + Sharp move
	var volRatioStr string
	if signals.VolumeRatio > 0 {
		volRatioStr = fmt.Sprintf("%.1fx", signals.VolumeRatio)
	} else {
		if isZH {
			volRatioStr = "数据不足"
		} else {
			volRatioStr = "insufficient data"
		}
	}
	if isZH {
		sb.WriteString(fmt.Sprintf("成交量: %s", volRatioStr))
	} else {
		sb.WriteString(fmt.Sprintf("Volume: %s", volRatioStr))
	}
	if signals.VolumeRatio > 0 {
		if isZH {
			switch {
			case signals.VolumeRatio < 0.5:
				sb.WriteString(" (20周期均量比, <0.5x)")
			case signals.VolumeRatio < 0.8:
				sb.WriteString(" (20周期均量比, 0.5-0.8x)")
			case signals.VolumeRatio < 1.25:
				sb.WriteString(" (20周期均量比, 0.8-1.25x)")
			case signals.VolumeRatio < 2.0:
				sb.WriteString(" (20周期均量比, 1.25-2x)")
			default:
				sb.WriteString(" (20周期均量比, >2x)")
			}
		} else {
			switch {
			case signals.VolumeRatio < 0.5:
				sb.WriteString(" (20-period avg ratio, <0.5x)")
			case signals.VolumeRatio < 0.8:
				sb.WriteString(" (20-period avg ratio, 0.5-0.8x)")
			case signals.VolumeRatio < 1.25:
				sb.WriteString(" (20-period avg ratio, 0.8-1.25x)")
			case signals.VolumeRatio < 2.0:
				sb.WriteString(" (20-period avg ratio, 1.25-2x)")
			default:
				sb.WriteString(" (20-period avg ratio, >2x)")
			}
		}
	}
	if signals.HasRecentSharpMove {
		if isZH {
			sharpPrefix := "急变"
				if signals.SharpMoveDirection == "up" {
				sharpPrefix = "急涨"
				} else if signals.SharpMoveDirection == "down" {
				sharpPrefix = "急跌"
				}
				sb.WriteString(fmt.Sprintf(" | %s: %s %+.2f%% (近5根K线波动超1.5%%阈值)", sharpPrefix, sharpMoveZH(signals.SharpMoveDirection), signals.SharpMovePct))
		} else {
			sb.WriteString(fmt.Sprintf(" | Sharp: %s %+.2f%% (>1.5%% over 5 bars)", signals.SharpMoveDirection, signals.SharpMovePct))
		}
	}
	sb.WriteString("\n")

	// OI context
	if signals.PriceOIAlignment != "" {
		if isZH {
			sb.WriteString(fmt.Sprintf("价格-OI: %s", priceOIZH(signals.PriceOIAlignment)))
		} else {
			sb.WriteString(fmt.Sprintf("Price-OI: %s", signals.PriceOIAlignment))
		}
		if signals.OIChangePct != 0 || signals.OIDeltaValue != 0 {
			if isZH {
				sb.WriteString(fmt.Sprintf(" (合约%+.2f%% | 价值%+.0f USDT)", signals.OIChangePct, signals.OIDeltaValue))
			} else {
				sb.WriteString(fmt.Sprintf(" (contracts %+.2f%% | value %+.0f USDT)", signals.OIChangePct, signals.OIDeltaValue))
			}
		}
		if isZH {
			switch signals.PriceOIAlignment {
			case "price_up_oi_up":
				sb.WriteString(" (价格上涨+持仓增加, 多头主动加仓, 趋势健康)")
			case "price_up_oi_down":
				sb.WriteString(" (价格上涨+持仓减少, 空头回补, 上涨动能存疑)")
			case "price_down_oi_up":
				sb.WriteString(" (价格下跌+持仓增加, 空头主动加仓, 趋势健康)")
			case "price_down_oi_down":
				sb.WriteString(" (价格下跌+持仓减少, 多头离场, 下跌动能存疑)")
			}
		} else {
			switch signals.PriceOIAlignment {
			case "price_up_oi_up":
				sb.WriteString(" (price up + OI up, longs actively adding, trend healthy)")
			case "price_up_oi_down":
				sb.WriteString(" (price up + OI down, short covering, momentum doubtful)")
			case "price_down_oi_up":
				sb.WriteString(" (price down + OI up, shorts actively adding, trend healthy)")
			case "price_down_oi_down":
				sb.WriteString(" (price down + OI down, longs exiting, momentum doubtful)")
			}
		}
			sb.WriteString("\n")
	}

	// Funding rate
	if data.FundingRate != 0 {
		if isZH {
			if data.FundingRate > 0 {
				sb.WriteString(fmt.Sprintf("资金费率: %+.4f%% (多头付费, 做空可收取费用, 持仓成本有利)\n", data.FundingRate*100))
			} else {
				sb.WriteString(fmt.Sprintf("资金费率: %+.4f%% (空头付费, 做多可收取费用, 持仓成本有利)\n", data.FundingRate*100))
			}
		} else {
			if data.FundingRate > 0 {
				sb.WriteString(fmt.Sprintf("Funding Rate: %+.4f%% (longs pay, short receives, favorable cost)\n", data.FundingRate*100))
			} else {
				sb.WriteString(fmt.Sprintf("Funding Rate: %+.4f%% (shorts pay, long receives, favorable cost)\n", data.FundingRate*100))
			}
		}
	}

	// ATR absolute value
	if signals.ATR14Value > 0 && price > 0 {
		atrPct := signals.ATR14Value / price * 100
		if isZH {
			sb.WriteString(fmt.Sprintf("ATR14: %.4f (14期真实波幅, 约占价格%.2f%%)\n", signals.ATR14Value, atrPct))
		} else {
			sb.WriteString(fmt.Sprintf("ATR14: %.4f (14-period ATR, ~%.2f%% of price)\n", signals.ATR14Value, atrPct))
		}
	}

	// Multi-timeframe volume
	if signals.VolumeRatio1h > 0 || signals.VolumeRatio4h > 0 {
		if isZH {
			sb.WriteString("成交量分布: 15M=" + volRatioStr)
			if signals.VolumeRatio1h > 0 {
				label := "0.8-1.25x"
				switch {
				case signals.VolumeRatio1h < 0.5:
					label = "<0.5x"
				case signals.VolumeRatio1h < 0.8:
					label = "0.5-0.8x"
				case signals.VolumeRatio1h < 1.25:
					label = "0.8-1.25x"
				case signals.VolumeRatio1h < 2.0:
					label = "1.25-2x"
				default:
					label = ">2x"
				}
				sb.WriteString(fmt.Sprintf(" | 1H=%.1fx(%s)", signals.VolumeRatio1h, label))
			}
			if signals.VolumeRatio4h > 0 {
				label := "0.8-1.25x"
				switch {
				case signals.VolumeRatio4h < 0.5:
					label = "<0.5x"
				case signals.VolumeRatio4h < 0.8:
					label = "0.5-0.8x"
				case signals.VolumeRatio4h < 1.25:
					label = "0.8-1.25x"
				case signals.VolumeRatio4h < 2.0:
					label = "1.25-2x"
				default:
					label = ">2x"
				}
				sb.WriteString(fmt.Sprintf(" | 4H=%.1fx(%s)", signals.VolumeRatio4h, label))
			}
			allLowZH := true
			if signals.VolumeRatio > 0 && signals.VolumeRatio >= 0.5 {
				allLowZH = false
			}
			if signals.VolumeRatio1h > 0 && signals.VolumeRatio1h >= 0.5 {
				allLowZH = false
			}
			if signals.VolumeRatio4h > 0 && signals.VolumeRatio4h >= 0.5 {
				allLowZH = false
			}
			hasAnyVolZH := signals.VolumeRatio > 0 || signals.VolumeRatio1h > 0 || signals.VolumeRatio4h > 0
			if hasAnyVolZH && allLowZH {
				sb.WriteString(" → 各周期均<0.5x")
			}
		} else {
			sb.WriteString("Volume Dist: 15M=" + volRatioStr)
			if signals.VolumeRatio1h > 0 {
				label := "0.8-1.25x"
				switch {
				case signals.VolumeRatio1h < 0.5:
					label = "<0.5x"
				case signals.VolumeRatio1h < 0.8:
					label = "0.5-0.8x"
				case signals.VolumeRatio1h < 1.25:
					label = "0.8-1.25x"
				case signals.VolumeRatio1h < 2.0:
					label = "1.25-2x"
				default:
					label = ">2x"
				}
				sb.WriteString(fmt.Sprintf(" | 1H=%.1fx(%s)", signals.VolumeRatio1h, label))
			}
			if signals.VolumeRatio4h > 0 {
				label := "0.8-1.25x"
				switch {
				case signals.VolumeRatio4h < 0.5:
					label = "<0.5x"
				case signals.VolumeRatio4h < 0.8:
					label = "0.5-0.8x"
				case signals.VolumeRatio4h < 1.25:
					label = "0.8-1.25x"
				case signals.VolumeRatio4h < 2.0:
					label = "1.25-2x"
				default:
					label = ">2x"
				}
				sb.WriteString(fmt.Sprintf(" | 4H=%.1fx(%s)", signals.VolumeRatio4h, label))
			}
			allLowEN := true
			if signals.VolumeRatio > 0 && signals.VolumeRatio >= 0.5 {
				allLowEN = false
			}
			if signals.VolumeRatio1h > 0 && signals.VolumeRatio1h >= 0.5 {
				allLowEN = false
			}
			if signals.VolumeRatio4h > 0 && signals.VolumeRatio4h >= 0.5 {
				allLowEN = false
			}
			hasAnyVolEN := signals.VolumeRatio > 0 || signals.VolumeRatio1h > 0 || signals.VolumeRatio4h > 0
			if hasAnyVolEN && allLowEN {
				sb.WriteString(" → all TFs <0.5x")
			}
		}
		sb.WriteString("\n")
	}

	// OBV trend
	if signals.OBVTrend != "" {
		obvLabel := signals.OBVTrend
		priceDown := data.PriceChange1h < 0
		if isZH {
			obvLabel = obvTrendZH(signals.OBVTrend)
			sb.WriteString(fmt.Sprintf("OBV趋势: %s", obvLabel))
			switch signals.OBVTrend {
			case "rising":
				if priceDown {
					sb.WriteString(" (价跌量增, 量价背离, 空头信号减弱, 需警惕反弹)")
				} else {
					sb.WriteString(" (价涨量增, 量价齐升, 多头信号健康)")
				}
			case "falling":
				if priceDown {
					sb.WriteString(" (价跌量减, 空头趋势获成交量确认)")
				} else {
					sb.WriteString(" (价涨量减, 量价背离, 多头信号减弱)")
				}
			case "flat":
				sb.WriteString(" (量能平稳, 趋势未获成交量确认)")
			}
		} else {
			sb.WriteString(fmt.Sprintf("OBV Trend: %s", obvLabel))
			switch signals.OBVTrend {
			case "rising":
				if priceDown {
					sb.WriteString(" (price down + volume up, bearish divergence, short signal weakening)")
				} else {
					sb.WriteString(" (price up + volume up, healthy momentum)")
				}
			case "falling":
				if priceDown {
					sb.WriteString(" (price down + volume down, bearish trend confirmed)")
				} else {
					sb.WriteString(" (price up + volume down, bullish divergence, long signal weakening)")
				}
			case "flat":
				sb.WriteString(" (volume flat, trend lacks volume confirmation)")
			}
		}
		// VWAP ratio
		if signals.VWAPRatio > 0 {
			vwapDev := (signals.VWAPRatio - 1.0) * 100
			if isZH {
				if vwapDev > 0 {
					sb.WriteString(fmt.Sprintf(" | VWAP比=%.4f (高于VWAP %.2f%%, 多方占优)", signals.VWAPRatio, vwapDev))
				} else {
					sb.WriteString(fmt.Sprintf(" | VWAP比=%.4f (低于VWAP %.2f%%, 空方略占优)", signals.VWAPRatio, -vwapDev))
				}
			} else {
				if vwapDev > 0 {
					sb.WriteString(fmt.Sprintf(" | VWAP Ratio=%.4f (above VWAP by %.2f%%, bulls dominant)", signals.VWAPRatio, vwapDev))
				} else {
					sb.WriteString(fmt.Sprintf(" | VWAP Ratio=%.4f (below VWAP by %.2f%%, bears dominant)", signals.VWAPRatio, -vwapDev))
				}
			}
		}
		sb.WriteString("\n")
	}

	// RSI divergence
	hasAlert := signals.RSIDivergenceAlert != "" && signals.RSIDivergenceAlert != "无"
	if hasAlert || signals.RSIBullishDiv || signals.RSIBearishDiv {
		if isZH {
			sb.WriteString("RSI背离(15M): ")
		} else {
			sb.WriteString("RSI Divergence(15M): ")
		}
		if hasAlert {
			if isZH {
				sb.WriteString(signals.RSIDivergenceAlert)
			} else {
				switch signals.RSIDivergenceAlert {
				case "底背离预警":
					sb.WriteString("Bullish divergence alert")
				case "顶背离预警":
					sb.WriteString("Bearish divergence alert")
				default:
					sb.WriteString(signals.RSIDivergenceAlert)
				}
			}
		}
		if signals.RSIBullishDiv {
			if hasAlert {
				sb.WriteString(" | ")
			}
			if isZH {
				sb.WriteString("看多 (价格创新低但RSI抬升, 下跌动能衰竭)")
			} else {
				sb.WriteString("Bullish (price lower low + RSI higher low, bearish momentum fading)")
			}
		}
		if signals.RSIBearishDiv {
			if hasAlert || signals.RSIBullishDiv {
				sb.WriteString(" | ")
			}
			if isZH {
				sb.WriteString("看空 (价格创新高但RSI下降, 上涨动能衰竭)")
			} else {
				sb.WriteString("Bearish (price higher high + RSI lower high, bullish momentum fading)")
			}
		}
		sb.WriteString("\n")
	}

	// BTC correlation
	if signals.BTCCorrelation != 0 {
		corrLabel := correlationLabel(signals.BTCCorrelation, isZH)
		if isZH {
			if signals.BTCCorrelation > 0 {
				sb.WriteString(fmt.Sprintf("BTC相关性: %.2f (%s, BTC若反向波动则本币大概率跟随, 注意系统性风险)\n", signals.BTCCorrelation, corrLabel))
			} else {
				sb.WriteString(fmt.Sprintf("BTC相关性: %.2f (%s, BTC与本币走势相反, 注意对冲机会)\n", signals.BTCCorrelation, corrLabel))
			}
		} else {
			if signals.BTCCorrelation > 0 {
				sb.WriteString(fmt.Sprintf("BTC Correlation: %.2f (%s, if BTC reverses this coin likely follows, watch systemic risk)\n", signals.BTCCorrelation, corrLabel))
			} else {
				sb.WriteString(fmt.Sprintf("BTC Correlation: %.2f (%s, inverse correlation, hedge opportunity)\n", signals.BTCCorrelation, corrLabel))
			}
		}
	}
}

// correlationLabel returns a human-readable label for Pearson correlation coefficient.
func correlationLabel(r float64, isZH bool) string {
	absR := r
	if absR < 0 {
		absR = -absR
	}
	var strength string
	if isZH {
		switch {
		case absR < 0.3:
			strength = "弱相关"
		case absR < 0.7:
			strength = "中等相关"
		default:
			strength = "强相关"
		}
		if r > 0 {
			return "正" + strength
		}
		return "负" + strength
	}
	switch {
	case absR < 0.3:
		strength = "weak"
	case absR < 0.7:
		strength = "moderate"
	default:
		strength = "strong"
	}
	if r > 0 {
		return "positive " + strength
	}
	return "negative " + strength
}

// biasDescription converts a bias label to a human-readable description.
func biasDescription(bias string, isZH bool) string {
	if isZH {
		switch bias {
		case "bullish":
			return "多头确认"
		case "bearish":
			return "空头确认"
		case "lean_bullish":
			return "偏多"
		case "lean_bearish":
			return "偏空"
		default:
			return "中性"
		}
	}
	switch bias {
	case "bullish":
		return "bullish confirmed"
	case "bearish":
		return "bearish confirmed"
	case "lean_bullish":
		return "lean bullish"
	case "lean_bearish":
		return "lean bearish"
	default:
		return "neutral"
	}
}

func volatilityZH(v string) string {
	switch v {
	case "low":
		return "低"
	case "normal":
		return "正常"
	case "high":
		return "高"
	case "extreme":
		return "极端"
	default:
		return v
	}
}

func consolidationZH(v string) string {
	switch v {
	case "tight":
		return "窄幅"
	case "moderate":
		return "中等"
	case "none":
		return "无"
	default:
		return v
	}
}

func priceOIZH(v string) string {
	switch v {
	case "price_up_oi_up":
		return "价涨OI增"
	case "price_up_oi_down":
		return "价涨OI减"
	case "price_down_oi_up":
		return "价跌OI增"
	case "price_down_oi_down":
		return "价跌OI减"
	case "price_up":
		return "价涨(OI数据缺失)"
	case "price_down":
		return "价跌(OI数据缺失)"
	default:
		return v
	}
}

func sharpMoveZH(v string) string {
	switch v {
	case "up":
		return "上涨"
	case "down":
		return "下跌"
	case "none":
		return "无"
	default:
		return v
	}
}

func obvTrendZH(v string) string {
	switch v {
	case "rising":
		return "上升"
	case "falling":
		return "下降"
	case "flat":
		return "持平"
	default:
		return v
	}
}

func (e *StrategyEngine) formatMarketData(data *market.Data, accountEquity float64) string {
	// Structured signal summary mode: pre-compute local signals, attach only 3 recent klines for verification
	if e.config.EnableStructuredPrompt {
		return e.formatStructuredMarketData(data, accountEquity)
	}

	var sb strings.Builder
	indicators := e.config.Indicators

	// Clearly label the coin symbol
	sb.WriteString(fmt.Sprintf("=== %s Market Data ===\n\n", data.Symbol))
	sb.WriteString(fmt.Sprintf("current_price = %.4f", data.CurrentPrice))

	if indicators.EnableEMA {
		sb.WriteString(fmt.Sprintf(", current_ema20 = %.3f", data.CurrentEMA20))
	}

	if indicators.EnableMACD {
		sb.WriteString(fmt.Sprintf(", current_macd = %.3f", data.CurrentMACD))
	}

	if indicators.EnableRSI {
		sb.WriteString(fmt.Sprintf(", current_rsi7 = %.3f", data.CurrentRSI7))
	}

	sb.WriteString("\n\n")

	if indicators.EnableOI || indicators.EnableFundingRate {
		sb.WriteString(fmt.Sprintf("Additional data for %s:\n\n", data.Symbol))

		if indicators.EnableOI && data.OpenInterest != nil {
			sb.WriteString(fmt.Sprintf("Open Interest: %.2f\n\n", data.OpenInterest.Latest))
		}

		if indicators.EnableFundingRate {
			sb.WriteString(fmt.Sprintf("Funding Rate: %.2e\n\n", data.FundingRate))
		}
	}

	if len(data.TimeframeData) > 0 {
		timeframeOrder := []string{"1m", "3m", "5m", "15m", "30m", "1h", "2h", "4h", "6h", "8h", "12h", "1d", "3d", "1w"}
		for _, tf := range timeframeOrder {
			if tfData, ok := data.TimeframeData[tf]; ok {
				sb.WriteString(fmt.Sprintf("=== %s Timeframe (oldest → latest) ===\n\n", strings.ToUpper(tf)))
				e.formatTimeframeSeriesData(&sb, tfData, indicators)
			}
		}
	} else {
		// Compatible with old data format
		if data.IntradaySeries != nil {
			klineConfig := indicators.Klines
			sb.WriteString(fmt.Sprintf("Intraday series (%s intervals, oldest → latest):\n\n", klineConfig.PrimaryTimeframe))

			if len(data.IntradaySeries.MidPrices) > 0 {
				sb.WriteString(fmt.Sprintf("Mid prices: %s\n\n", formatFloatSlice(tailFloatSlice(data.IntradaySeries.MidPrices, 5))))
			}

			if indicators.EnableEMA && len(data.IntradaySeries.EMA20Values) > 0 {
				sb.WriteString(fmt.Sprintf("EMA indicators (20-period): %s\n\n", formatFloatSlice(tailFloatSlice(data.IntradaySeries.EMA20Values, 5))))
			}

			if indicators.EnableMACD && len(data.IntradaySeries.MACDValues) > 0 {
				sb.WriteString(fmt.Sprintf("MACD indicators: %s\n\n", formatFloatSlice(tailFloatSlice(data.IntradaySeries.MACDValues, 5))))
			}

			if indicators.EnableRSI {
				if len(data.IntradaySeries.RSI7Values) > 0 {
					sb.WriteString(fmt.Sprintf("RSI indicators (7-Period): %s\n\n", formatFloatSlice(tailFloatSlice(data.IntradaySeries.RSI7Values, 5))))
				}
				if len(data.IntradaySeries.RSI14Values) > 0 {
					sb.WriteString(fmt.Sprintf("RSI indicators (14-Period): %s\n\n", formatFloatSlice(tailFloatSlice(data.IntradaySeries.RSI14Values, 5))))
				}
			}

			if indicators.EnableVolume && len(data.IntradaySeries.Volume) > 0 {
				sb.WriteString(fmt.Sprintf("Volume: %s\n\n", formatFloatSlice(tailFloatSlice(data.IntradaySeries.Volume, 5))))
			}

			if indicators.EnableATR {
				sb.WriteString(fmt.Sprintf("3m ATR (14-period): %.3f\n\n", data.IntradaySeries.ATR14))
			}
		}

		if data.LongerTermContext != nil && indicators.Klines.EnableMultiTimeframe {
			sb.WriteString(fmt.Sprintf("Longer-term context (%s timeframe):\n\n", indicators.Klines.LongerTimeframe))

			if indicators.EnableEMA {
				sb.WriteString(fmt.Sprintf("20-Period EMA: %.3f vs. 50-Period EMA: %.3f\n\n",
					data.LongerTermContext.EMA20, data.LongerTermContext.EMA50))
			}

			if indicators.EnableATR {
				sb.WriteString(fmt.Sprintf("3-Period ATR: %.3f vs. 14-Period ATR: %.3f\n\n",
					data.LongerTermContext.ATR3, data.LongerTermContext.ATR14))
			}

			if indicators.EnableVolume {
				sb.WriteString(fmt.Sprintf("Current Volume: %.3f vs. Average Volume: %.3f\n\n",
					data.LongerTermContext.CurrentVolume, data.LongerTermContext.AverageVolume))
			}

			if indicators.EnableMACD && len(data.LongerTermContext.MACDValues) > 0 {
				sb.WriteString(fmt.Sprintf("MACD indicators: %s\n\n", formatFloatSlice(tailFloatSlice(data.LongerTermContext.MACDValues, 5))))
			}

			if indicators.EnableRSI && len(data.LongerTermContext.RSI14Values) > 0 {
				sb.WriteString(fmt.Sprintf("RSI indicators (14-Period): %s\n\n", formatFloatSlice(tailFloatSlice(data.LongerTermContext.RSI14Values, 5))))
			}
		}
	}

	return sb.String()
}

func (e *StrategyEngine) formatTimeframeSeriesData(sb *strings.Builder, data *market.TimeframeSeriesData, indicators store.IndicatorConfig) {
	if len(data.Klines) > 0 {
		sb.WriteString("Time(UTC)      Open      High      Low       Close     Volume\n")
		start := 0
		if len(data.Klines) > 3 {
			start = len(data.Klines) - 3
		}
		for i := start; i < len(data.Klines); i++ {
			k := data.Klines[i]
			t := time.Unix(k.Time/1000, 0).UTC()
			timeStr := t.Format("01-02 15:04")
			marker := ""
			if i == len(data.Klines)-1 {
				marker = "  <- current"
			}
			sb.WriteString(fmt.Sprintf("%-14s %-9.4f %-9.4f %-9.4f %-9.4f %-12.2f%s\n",
				timeStr, k.Open, k.High, k.Low, k.Close, k.Volume, marker))
		}
		sb.WriteString("\n")
	} else if len(data.MidPrices) > 0 {
		sb.WriteString(fmt.Sprintf("Mid prices: %s\n\n", formatFloatSlice(tailFloatSlice(data.MidPrices, 5))))
		if indicators.EnableVolume && len(data.Volume) > 0 {
			sb.WriteString(fmt.Sprintf("Volume: %s\n\n", formatFloatSlice(tailFloatSlice(data.Volume, 5))))
		}
	}

	if indicators.EnableEMA {
		if len(data.EMA20Values) > 0 {
			sb.WriteString(fmt.Sprintf("EMA20: %s\n", formatFloatSlice(tailFloatSlice(data.EMA20Values, 5))))
		}
		if len(data.EMA50Values) > 0 {
			sb.WriteString(fmt.Sprintf("EMA50: %s\n", formatFloatSlice(tailFloatSlice(data.EMA50Values, 5))))
		}
	}

	if indicators.EnableMACD && len(data.MACDValues) > 0 {
		sb.WriteString(fmt.Sprintf("MACD: %s\n", formatFloatSlice(tailFloatSlice(data.MACDValues, 5))))
	}

	if indicators.EnableRSI {
		if len(data.RSI7Values) > 0 {
			sb.WriteString(fmt.Sprintf("RSI7: %s\n", formatFloatSlice(tailFloatSlice(data.RSI7Values, 5))))
		}
		if len(data.RSI14Values) > 0 {
			sb.WriteString(fmt.Sprintf("RSI14: %s\n", formatFloatSlice(tailFloatSlice(data.RSI14Values, 5))))
		}
	}

	if indicators.EnableATR && data.ATR14 > 0 {
		sb.WriteString(fmt.Sprintf("ATR14: %.4f\n", data.ATR14))
	}

	if indicators.EnableBOLL && len(data.BOLLUpper) > 0 {
		sb.WriteString(fmt.Sprintf("BOLL Upper: %s\n", formatFloatSlice(tailFloatSlice(data.BOLLUpper, 5))))
		sb.WriteString(fmt.Sprintf("BOLL Middle: %s\n", formatFloatSlice(tailFloatSlice(data.BOLLMiddle, 5))))
		sb.WriteString(fmt.Sprintf("BOLL Lower: %s\n", formatFloatSlice(tailFloatSlice(data.BOLLLower, 5))))
	}

	sb.WriteString("\n")
}

func (e *StrategyEngine) formatQuantData(data *QuantData) string {
	if data == nil {
		return ""
	}

	indicators := e.config.Indicators
	if !indicators.EnableQuantOI && !indicators.EnableQuantNetflow {
		return ""
	}

	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("📊 %s Quantitative Data:\n", data.Symbol))

	if len(data.PriceChange) > 0 {
		sb.WriteString("Price Change: ")
		timeframes := []string{"5m", "15m", "1h", "4h", "12h", "24h"}
		parts := []string{}
		for _, tf := range timeframes {
			if v, ok := data.PriceChange[tf]; ok {
				parts = append(parts, fmt.Sprintf("%s: %+.4f%%", tf, v*100))
			}
		}
		sb.WriteString(strings.Join(parts, " | "))
		sb.WriteString("\n")
	}

	if indicators.EnableQuantNetflow && data.Netflow != nil {
		sb.WriteString("Fund Flow (Netflow):\n")
		timeframes := []string{"5m", "15m", "1h", "4h", "12h", "24h"}

		if data.Netflow.Institution != nil {
			if data.Netflow.Institution.Future != nil && len(data.Netflow.Institution.Future) > 0 {
				sb.WriteString("  Institutional Futures:\n")
				for _, tf := range timeframes {
					if v, ok := data.Netflow.Institution.Future[tf]; ok {
						sb.WriteString(fmt.Sprintf("    %s: %s\n", tf, formatFlowValue(v)))
					}
				}
			}
			if data.Netflow.Institution.Spot != nil && len(data.Netflow.Institution.Spot) > 0 {
				sb.WriteString("  Institutional Spot:\n")
				for _, tf := range timeframes {
					if v, ok := data.Netflow.Institution.Spot[tf]; ok {
						sb.WriteString(fmt.Sprintf("    %s: %s\n", tf, formatFlowValue(v)))
					}
				}
			}
		}

		if data.Netflow.Personal != nil {
			if data.Netflow.Personal.Future != nil && len(data.Netflow.Personal.Future) > 0 {
				sb.WriteString("  Retail Futures:\n")
				for _, tf := range timeframes {
					if v, ok := data.Netflow.Personal.Future[tf]; ok {
						sb.WriteString(fmt.Sprintf("    %s: %s\n", tf, formatFlowValue(v)))
					}
				}
			}
			if data.Netflow.Personal.Spot != nil && len(data.Netflow.Personal.Spot) > 0 {
				sb.WriteString("  Retail Spot:\n")
				for _, tf := range timeframes {
					if v, ok := data.Netflow.Personal.Spot[tf]; ok {
						sb.WriteString(fmt.Sprintf("    %s: %s\n", tf, formatFlowValue(v)))
					}
				}
			}
		}
	}

	if indicators.EnableQuantOI && len(data.OI) > 0 {
		for exchange, oiData := range data.OI {
			if len(oiData.Delta) > 0 {
				sb.WriteString(fmt.Sprintf("Open Interest (%s):\n", exchange))
				for _, tf := range []string{"5m", "15m", "1h", "4h", "12h", "24h"} {
					if d, ok := oiData.Delta[tf]; ok {
						sb.WriteString(fmt.Sprintf("    %s: %+.4f%% (%s)\n", tf, d.OIDeltaPercent, formatFlowValue(d.OIDeltaValue)))
					}
				}
			}
		}
	}

	return sb.String()
}

// formatBinanceQuantData formats free Binance quant data into prompt text.
func (e *StrategyEngine) formatBinanceQuantData(data *BinanceQuantData) string {
	if data == nil {
		return ""
	}

	indicators := e.config.Indicators
	if !indicators.EnableBinanceQuant {
		return ""
	}

	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("📊 %s Binance Free Quant Data:\n", data.Symbol))

	if indicators.EnableBinanceQuantPrice {
		sb.WriteString(fmt.Sprintf("  24h Change: %+.2f%% | 24h Volume: %.2fM USDT\n",
			data.PriceChange24h, data.QuoteVolume24h/1e6))
	}

	if indicators.EnableBinanceQuantOI && data.OpenInterest > 0 {
		sb.WriteString(fmt.Sprintf("  Open Interest: %.2fM USDT\n", data.OpenInterest/1e6))
	}

	if indicators.EnableBinanceQuantLSR && data.LongShortRatio > 0 {
		sb.WriteString(fmt.Sprintf("  Top Traders Long/Short Ratio: %.2f (>1=long bias, <1=short bias)\n", data.LongShortRatio))
	}

	return sb.String()
}

func formatFlowValue(v float64) string {
	sign := ""
	if v >= 0 {
		sign = "+"
	}
	absV := v
	if absV < 0 {
		absV = -absV
	}
	if absV >= 1e9 {
		return fmt.Sprintf("%s%.2fB", sign, v/1e9)
	} else if absV >= 1e6 {
		return fmt.Sprintf("%s%.2fM", sign, v/1e6)
	} else if absV >= 1e3 {
		return fmt.Sprintf("%s%.2fK", sign, v/1e3)
	}
	return fmt.Sprintf("%s%.2f", sign, v)
}

func formatFloatSlice(values []float64) string {
	strValues := make([]string, len(values))
	for i, v := range values {
		strValues[i] = fmt.Sprintf("%.4f", v)
	}
	return "[" + strings.Join(strValues, ", ") + "]"
}

// tailFloatSlice returns the last n elements of a float64 slice.
func tailFloatSlice(values []float64, n int) []float64 {
	if len(values) <= n {
		return values
	}
	return values[len(values)-n:]
}

// getTrendLabel returns a trend label based on 1H EMA20 and MACD.
func getTrendLabel(data *market.Data) string {
	return getTrendLabelLang(data, false)
}

func getTrendLabelLang(data *market.Data, isZH bool) string {
	price := data.CurrentPrice
	if price <= 0 {
		if isZH {
			return "未知"
		}
		return "unknown"
	}

	var ema20, macd float64
	hasEMA := false
	if td, ok := data.TimeframeData["1h"]; ok && len(td.EMA20Values) > 0 {
		ema20 = td.EMA20Values[len(td.EMA20Values)-1]
		hasEMA = true
		if len(td.MACDValues) > 0 {
			macd = td.MACDValues[len(td.MACDValues)-1]
		}
	}

	if !hasEMA {
		if isZH {
			return "未知"
		}
		return "unknown"
	}

	aboveEMA := price > ema20
	macdPositive := macd > 0

	if aboveEMA && macdPositive {
		if isZH {
			return "多头"
		}
		return "bullish"
	}
	if !aboveEMA && !macdPositive {
		if isZH {
			return "空头"
		}
		return "bearish"
	}
	if isZH {
		return "震荡"
	}
	return "neutral"
}

// getSessionLabel returns the current trading session based on UTC time.
func getSessionLabel(currentTimeUTC string) string {
	return getSessionLabelLang(currentTimeUTC, false)
}

func getSessionLabelLang(currentTimeUTC string, isZH bool) string {
	t, err := time.Parse("2006-01-02 15:04:05 UTC", currentTimeUTC)
	if err != nil {
		t, err = time.Parse("2006-01-02 15:04:05", currentTimeUTC)
		if err != nil {
			if isZH {
				return "未知"
			}
			return "unknown"
		}
	}

	hour := t.Hour()
	if isZH {
		switch {
		case hour >= 0 && hour < 8:
			return "亚洲盘 (UTC 00-08) — 流动性低，假突破多"
		case hour >= 8 && hour < 16:
			return "欧洲盘 (UTC 08-16) — 中等流动性"
		default:
			return "美洲盘 (UTC 16-24) — 流动性高，趋势延续强"
		}
	}
	switch {
	case hour >= 0 && hour < 8:
		return "Asian (UTC 00-08) — low liquidity, false breakouts common"
	case hour >= 8 && hour < 16:
		return "European (UTC 08-16) — moderate liquidity"
	default:
		return "US (UTC 16-24) — high liquidity, trend continuation strong"
	}
}
