package api

import (
	"net/http"
	"nofx/kernel"
	"nofx/mcp"
	"nofx/store"
	"time"

	"github.com/gin-gonic/gin"
)

// BacktestRequest request body for running a backtest
type BacktestRequest struct {
	Symbols        []string             `json:"symbols" binding:"required,min=1"`
	Timeframe      string               `json:"timeframe" binding:"required"`
	StartTime      time.Time            `json:"start_time" binding:"required"`
	EndTime        time.Time            `json:"end_time" binding:"required"`
	InitialBalance float64              `json:"initial_balance" binding:"required,min=100"`
	StrategyConfig store.StrategyConfig `json:"strategy_config" binding:"required"`
	SampleInterval int                  `json:"sample_interval"`
	Model          string               `json:"model"`
}

// RunBacktest handles backtest execution
func (s *Server) RunBacktest(c *gin.Context) {
	var req BacktestRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	if req.EndTime.Before(req.StartTime) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "end_time must be after start_time"})
		return
	}

	maxDuration := 30 * 24 * time.Hour
	if req.EndTime.Sub(req.StartTime) > maxDuration {
		c.JSON(http.StatusBadRequest, gin.H{"error": "backtest period cannot exceed 30 days"})
		return
	}

	// Create AI client for backtest
	model := req.Model
	if model == "" {
		model = "deepseek"
	}
	mcpClient := mcp.NewClient(mcp.WithModel(model))

	config := kernel.BacktestConfig{
		Symbols:        req.Symbols,
		Timeframe:      req.Timeframe,
		StartTime:      req.StartTime,
		EndTime:        req.EndTime,
		InitialBalance: req.InitialBalance,
		StrategyConfig: req.StrategyConfig,
		SampleInterval: req.SampleInterval,
	}

	runner := kernel.NewBacktestRunner(config, mcpClient)
	result, err := runner.Run()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	c.JSON(http.StatusOK, result)
}

// CycleReplayRequest request body for running a cycle replay backtest
type CycleReplayRequest struct {
	TraderID       string  `json:"trader_id" binding:"required"`
	FromCycle      int     `json:"from_cycle" binding:"required"`
	ToCycle        int     `json:"to_cycle" binding:"required"`
	InitialBalance float64 `json:"initial_balance" binding:"required,min=100"`
	Model          string  `json:"model"`
}

// RunCycleReplay handles cycle replay backtest execution
// Re-runs AI decisions from saved cycle snapshots using current code/prompt
func (s *Server) RunCycleReplay(c *gin.Context) {
	var req CycleReplayRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	if req.FromCycle > req.ToCycle {
		c.JSON(http.StatusBadRequest, gin.H{"error": "from_cycle must be <= to_cycle"})
		return
	}

	// Fetch trader's strategy config
	userID := c.GetString("user_id")
	traderConfig, err := s.store.Trader().GetFullConfig(userID, req.TraderID)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "trader not found: " + err.Error()})
		return
	}

	var strategyConfig store.StrategyConfig
	if traderConfig.Strategy != nil {
		parsed, err := traderConfig.Strategy.ParseConfig()
		if err == nil {
			strategyConfig = *parsed
		}
	}
	if strategyConfig.CoinSource.SourceType == "" {
		strategyConfig = store.GetDefaultStrategyConfig("zh")
	}

	// Create AI client
	model := req.Model
	if model == "" {
		model = "deepseek"
	}
	mcpClient := mcp.NewClient(mcp.WithModel(model))

	config := kernel.CycleReplayConfig{
		TraderID:       req.TraderID,
		FromCycle:      req.FromCycle,
		ToCycle:        req.ToCycle,
		InitialBalance: req.InitialBalance,
		StrategyConfig: strategyConfig,
		Model:          model,
	}

	runner := kernel.NewCycleReplayRunner(config, mcpClient, s.store)
	result, err := runner.Run()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	c.JSON(http.StatusOK, result)
}
