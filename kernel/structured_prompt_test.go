package kernel

import (
	"fmt"
	"nofx/market"
	"nofx/store"
	"testing"
)

// TestStructuredPromptOutput demonstrates the structured prompt format with mock data
func TestStructuredPromptOutput(t *testing.T) {
	// Create a config with structured prompt enabled
	config := &store.StrategyConfig{
		Language: "zh",
		Indicators: store.IndicatorConfig{
			EnableEMA:  true,
			EnableMACD: true,
			EnableRSI:  true,
			EMAPeriods: []int{20, 50},
			RSIPeriods: []int{7, 14},
			Klines: store.KlineConfig{
				PrimaryTimeframe: "15m",
				LongerTimeframe:  "1h",
			},
			EnableOI:         true,
			EnableFundingRate: true,
			EnableBOLL:       true,
			EnableVolume:     true,
		},
		EnableStructuredPrompt: true,
	}
	engine := NewStrategyEngine(config)

	// Build mock market data simulating BIOUSDT cycle 1195
	price := 0.0594
	data := &market.Data{
		Symbol:       "BIOUSDT",
		CurrentPrice: price,
		TimeframeData: map[string]*market.TimeframeSeriesData{
			"1h": buildTimeframeData("1h", price, 0.0558, 0.0528, 0.0023, 69.8, []market.KlineBar{
				{Time: 1746842400000, Open: 0.0572, High: 0.0590, Low: 0.0571, Close: 0.0578, Volume: 114962667},
				{Time: 1746846000000, Open: 0.0578, High: 0.0599, Low: 0.0565, Close: 0.0596, Volume: 112391391},
				{Time: 1746849600000, Open: 0.0596, High: 0.0606, Low: 0.0593, Close: 0.0594, Volume: 27851668},
			}),
			"15m": buildTimeframeData("15m", price, 0.0578, 0.0565, 0.0006, 68.0, []market.KlineBar{
				{Time: 1746847800000, Open: 0.0570, High: 0.0588, Low: 0.0565, Close: 0.0587, Volume: 26223967},
				{Time: 1746848700000, Open: 0.0587, High: 0.0599, Low: 0.0586, Close: 0.0596, Volume: 51325550},
				{Time: 1746849600000, Open: 0.0596, High: 0.0606, Low: 0.0593, Close: 0.0594, Volume: 27851668},
			}),
			"5m": buildTimeframeData("5m", price, 0.0583, 0.0578, 0.0006, 69.9, []market.KlineBar{
				{Time: 1746849300000, Open: 0.0598, High: 0.0598, Low: 0.0593, Close: 0.0594, Volume: 4892426},
				{Time: 1746849000000, Open: 0.0595, High: 0.0599, Low: 0.0593, Close: 0.0598, Volume: 5123456},
				{Time: 1746848700000, Open: 0.0593, High: 0.0596, Low: 0.0592, Close: 0.0595, Volume: 4234567},
			}),
		},
		OpenInterest: &market.OIData{
			Latest: 386946477,
		},
		FundingRate: 0.00005,
	}

	result := engine.formatStructuredMarketData(data, 500)

	// Print the full output
	fmt.Println("========== 结构化信号摘要输出 ==========")
	fmt.Println(result)
	fmt.Println("========================================")

	// Basic sanity checks
	if result == "" {
		t.Fatal("structured output should not be empty")
	}
}

// buildTimeframeData creates TimeframeSeriesData with given parameters
// price = current price used for MACD/RSI dummy values
func buildTimeframeData(tf string, price, ema20, ema50, macd, rsi float64, klines []market.KlineBar) *market.TimeframeSeriesData {
	return &market.TimeframeSeriesData{
		Timeframe:   tf,
		Klines:      klines,
		EMA20Values: []float64{ema20, ema20, ema20, ema20, ema20},
		EMA50Values: []float64{ema50, ema50, ema50, ema50, ema50},
		MACDValues:  []float64{macd, macd, macd, macd, macd},
		RSI7Values:  []float64{rsi, rsi, rsi, rsi, rsi},
	}
}
