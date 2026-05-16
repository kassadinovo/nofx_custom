package api

import (
	"archive/zip"
	"bytes"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"nofx/logger"
	"nofx/market"
	"nofx/store"

	"github.com/gin-gonic/gin"
)

// handleTraderList Trader list
func (s *Server) handleTraderList(c *gin.Context) {
	userID := c.GetString("user_id")
	traders, err := s.store.Trader().List(userID)
	if err != nil {
		SafeInternalError(c, "Failed to get trader list", err)
		return
	}

	result := make([]map[string]interface{}, 0, len(traders))
	for _, trader := range traders {
		// Get real-time running status
		isRunning := trader.IsRunning
		if at, err := s.traderManager.GetTrader(trader.ID); err == nil {
			status := at.GetStatus()
			if running, ok := status["is_running"].(bool); ok {
				isRunning = running
			}
		}

		// Get strategy name if strategy_id is set
		var strategyName string
		if trader.StrategyID != "" {
			if strategy, err := s.store.Strategy().Get(userID, trader.StrategyID); err == nil {
				strategyName = strategy.Name
			}
		}

		// Return complete AIModelID (e.g. "admin_deepseek"), don't truncate
		// Frontend needs complete ID to verify model exists (consistent with handleGetTraderConfig)
		result = append(result, map[string]interface{}{
			"trader_id":           trader.ID,
			"trader_name":         trader.Name,
			"ai_model":            trader.AIModelID, // Use complete ID
			"exchange_id":         trader.ExchangeID,
			"is_running":          isRunning,
			"show_in_competition": trader.ShowInCompetition,
			"initial_balance":     trader.InitialBalance,
			"strategy_id":         trader.StrategyID,
			"strategy_name":       strategyName,
		})
	}

	c.JSON(http.StatusOK, result)
}

// handleGetTraderConfig Get trader detailed configuration
func (s *Server) handleGetTraderConfig(c *gin.Context) {
	userID := c.GetString("user_id")
	traderID := c.Param("id")

	if traderID == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Trader ID cannot be empty"})
		return
	}

	fullCfg, err := s.store.Trader().GetFullConfig(userID, traderID)
	if err != nil {
		SafeNotFound(c, "Trader config")
		return
	}
	traderConfig := fullCfg.Trader

	// Get real-time running status
	isRunning := traderConfig.IsRunning
	if at, err := s.traderManager.GetTrader(traderID); err == nil {
		status := at.GetStatus()
		if running, ok := status["is_running"].(bool); ok {
			isRunning = running
		}
	}

	// Return complete model ID without conversion, consistent with frontend model list
	aiModelID := traderConfig.AIModelID

	result := map[string]interface{}{
		"trader_id":             traderConfig.ID,
		"trader_name":           traderConfig.Name,
		"ai_model":              aiModelID,
		"exchange_id":           traderConfig.ExchangeID,
		"strategy_id":           traderConfig.StrategyID,
		"initial_balance":       traderConfig.InitialBalance,
		"scan_interval_minutes": traderConfig.ScanIntervalMinutes,
		"btc_eth_leverage":      traderConfig.BTCETHLeverage,
		"altcoin_leverage":      traderConfig.AltcoinLeverage,
		"trading_symbols":       traderConfig.TradingSymbols,
		"custom_prompt":         traderConfig.CustomPrompt,
		"override_base_prompt":  traderConfig.OverrideBasePrompt,
		"is_cross_margin":       traderConfig.IsCrossMargin,
		"use_ai500":             traderConfig.UseAI500,
		"use_oi_top":            traderConfig.UseOITop,
		"reverse_operation":     traderConfig.ReverseOperation,
		"is_running":            isRunning,
	}

	c.JSON(http.StatusOK, result)
}

// handleStatus System status
func (s *Server) handleStatus(c *gin.Context) {
	_, traderID, err := s.getTraderFromQuery(c)
	if err != nil {
		SafeBadRequest(c, "Invalid trader ID")
		return
	}

	trader, err := s.traderManager.GetTrader(traderID)
	if err != nil {
		SafeNotFound(c, "Trader")
		return
	}

	status := trader.GetStatus()
	c.JSON(http.StatusOK, status)
}

// handleAccount Account information
func (s *Server) handleAccount(c *gin.Context) {
	_, traderID, err := s.getTraderFromQuery(c)
	if err != nil {
		SafeBadRequest(c, "Invalid trader ID")
		return
	}

	trader, err := s.traderManager.GetTrader(traderID)
	if err != nil {
		SafeNotFound(c, "Trader")
		return
	}

	logger.Infof("📊 Received account info request [%s]", trader.GetName())
	account, err := trader.GetAccountInfo()
	if err != nil {
		SafeInternalError(c, "Get account info", err)
		return
	}

	logger.Infof("✓ Returning account info [%s]: equity=%.2f, available=%.2f, pnl=%.2f (%.2f%%)",
		trader.GetName(),
		account["total_equity"],
		account["available_balance"],
		account["total_pnl"],
		account["total_pnl_pct"])
	c.JSON(http.StatusOK, account)
}

// handlePositions Position list
func (s *Server) handlePositions(c *gin.Context) {
	_, traderID, err := s.getTraderFromQuery(c)
	if err != nil {
		SafeBadRequest(c, "Invalid trader ID")
		return
	}

	trader, err := s.traderManager.GetTrader(traderID)
	if err != nil {
		// Trader not running — for simulation, fall back to DB positions
		if s.store != nil {
			traderCfg, dbErr := s.store.Trader().GetByID(traderID)
			if dbErr == nil {
				exchangeCfg, exErr := s.store.Exchange().GetByID(traderCfg.UserID, traderCfg.ExchangeID)
				if exErr == nil && exchangeCfg.ExchangeType == store.ExchangeTypeSimulation {
					dbPositions, posErr := s.store.Position().GetOpenPositions(traderID)
					if posErr != nil {
						SafeInternalError(c, "Get positions", posErr)
						return
					}
					result := make([]map[string]interface{}, 0, len(dbPositions))
					for _, pos := range dbPositions {
						qty := pos.Quantity
						if pos.Side == "short" {
							qty = -qty
						}
						result = append(result, map[string]interface{}{
							"symbol":           pos.Symbol,
							"side":             pos.Side,
							"entryPrice":       pos.EntryPrice,
							"markPrice":        pos.EntryPrice, // no live price when stopped
							"positionAmt":      qty,
							"unRealizedProfit": 0.0,
							"liquidationPrice": 0.0,
							"leverage":         float64(pos.Leverage),
						})
					}
					c.JSON(http.StatusOK, result)
					return
				}
			}
		}
		SafeNotFound(c, "Trader")
		return
	}

	positions, err := trader.GetPositions()
	if err != nil {
		SafeInternalError(c, "Get positions", err)
		return
	}

	c.JSON(http.StatusOK, positions)
}

// handlePositionHistory Historical closed positions with statistics
func (s *Server) handlePositionHistory(c *gin.Context) {
	_, traderID, err := s.getTraderFromQuery(c)
	if err != nil {
		SafeBadRequest(c, "Invalid trader ID")
		return
	}

	trader, err := s.traderManager.GetTrader(traderID)
	if err != nil {
		SafeNotFound(c, "Trader")
		return
	}

	// Get optional query parameters
	limitStr := c.DefaultQuery("limit", "100")
	limit := 100
	if l, err := strconv.Atoi(limitStr); err == nil && l > 0 && l <= 500 {
		limit = l
	}

	// Get store
	store := trader.GetStore()
	if store == nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Store not available"})
		return
	}

	// Get closed positions
	positions, err := store.Position().GetClosedPositions(trader.GetID(), limit)
	if err != nil {
		SafeInternalError(c, "Get position history", err)
		return
	}

	// Get statistics
	stats, _ := store.Position().GetFullStats(trader.GetID())

	// Get symbol stats
	symbolStats, _ := store.Position().GetSymbolStats(trader.GetID(), 10)

	// Get direction stats
	directionStats, _ := store.Position().GetDirectionStats(trader.GetID())

	c.JSON(http.StatusOK, gin.H{
		"positions":       positions,
		"stats":           stats,
		"symbol_stats":    symbolStats,
		"direction_stats": directionStats,
	})
}

// handleTrades Historical trades list
func (s *Server) handleTrades(c *gin.Context) {
	_, traderID, err := s.getTraderFromQuery(c)
	if err != nil {
		SafeBadRequest(c, "Invalid trader ID")
		return
	}

	trader, err := s.traderManager.GetTrader(traderID)
	if err != nil {
		SafeNotFound(c, "Trader")
		return
	}

	// Get optional query parameters
	symbol := c.Query("symbol")
	limitStr := c.DefaultQuery("limit", "100")
	limit := 100
	if l, err := strconv.Atoi(limitStr); err == nil && l > 0 {
		limit = l
	}

	// Normalize symbol (add USDT suffix if not present)
	if symbol != "" {
		symbol = market.Normalize(symbol)
	}

	// Get trades from store
	store := trader.GetStore()
	if store == nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Store not available"})
		return
	}

	allTrades, err := store.Position().GetRecentTrades(trader.GetID(), limit)
	if err != nil {
		SafeInternalError(c, "Get trades", err)
		return
	}

	// Filter by symbol if specified
	if symbol != "" {
		var result []interface{}
		for _, trade := range allTrades {
			if trade.Symbol == symbol {
				result = append(result, trade)
			}
		}
		c.JSON(http.StatusOK, result)
		return
	}

	c.JSON(http.StatusOK, allTrades)
}

// handleOrders Order list (all orders including open, close, stop loss, take profit, etc.)
func (s *Server) handleOrders(c *gin.Context) {
	_, traderID, err := s.getTraderFromQuery(c)
	if err != nil {
		SafeBadRequest(c, "Invalid trader ID")
		return
	}

	trader, err := s.traderManager.GetTrader(traderID)
	if err != nil {
		SafeNotFound(c, "Trader")
		return
	}

	// Get optional query parameters
	symbol := c.Query("symbol")
	statusFilter := c.Query("status") // NEW, FILLED, CANCELED, etc.
	limitStr := c.DefaultQuery("limit", "100")
	limit := 100
	if l, err := strconv.Atoi(limitStr); err == nil && l > 0 {
		limit = l
	}

	// Normalize symbol (add USDT suffix if not present)
	if symbol != "" {
		symbol = market.Normalize(symbol)
	}

	// Get orders from store
	store := trader.GetStore()
	if store == nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Store not available"})
		return
	}

	// Get orders with filters applied at database level
	orders, err := store.Order().GetTraderOrdersFiltered(trader.GetID(), symbol, statusFilter, limit)
	if err != nil {
		SafeInternalError(c, "Get orders", err)
		return
	}

	c.JSON(http.StatusOK, orders)
}

// handleOrderFills Order fill details (all fills for a specific order)
func (s *Server) handleOrderFills(c *gin.Context) {
	orderIDStr := c.Param("id")
	orderID, err := strconv.ParseInt(orderIDStr, 10, 64)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid order ID"})
		return
	}

	_, traderID, err := s.getTraderFromQuery(c)
	if err != nil {
		SafeBadRequest(c, "Invalid trader ID")
		return
	}

	trader, err := s.traderManager.GetTrader(traderID)
	if err != nil {
		SafeNotFound(c, "Trader")
		return
	}

	store := trader.GetStore()
	if store == nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Store not available"})
		return
	}

	// Get fills for this order
	fills, err := store.Order().GetOrderFills(orderID)
	if err != nil {
		SafeInternalError(c, "Get order fills", err)
		return
	}

	c.JSON(http.StatusOK, fills)
}

// handleOpenOrders Get open orders (pending SL/TP) from exchange
func (s *Server) handleOpenOrders(c *gin.Context) {
	_, traderID, err := s.getTraderFromQuery(c)
	if err != nil {
		SafeBadRequest(c, "Invalid trader ID")
		return
	}

	trader, err := s.traderManager.GetTrader(traderID)
	if err != nil {
		SafeNotFound(c, "Trader")
		return
	}

	// Get symbol parameter (required for exchange query)
	symbol := c.Query("symbol")
	if symbol == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "symbol parameter is required"})
		return
	}

	// Normalize symbol
	symbol = market.Normalize(symbol)

	// Get open orders from exchange
	openOrders, err := trader.GetOpenOrders(symbol)
	if err != nil {
		SafeInternalError(c, "Get open orders", err)
		return
	}

	c.JSON(http.StatusOK, openOrders)
}

// handleExportPositionPrompts exports System Prompt, User Prompt and CoT for selected positions as a ZIP
func (s *Server) handleExportPositionPrompts(c *gin.Context) {
	var req struct {
		PositionIDs []int64 `json:"position_ids" binding:"required,min=1"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		SafeBadRequest(c, "Invalid request: position_ids array required")
		return
	}

	positions, err := s.store.Position().GetPositionsByIDs(req.PositionIDs)
	if err != nil {
		SafeInternalError(c, "Get positions", err)
		return
	}

	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)

	for _, pos := range positions {
		if err := s.writePositionPromptZipEntry(zw, pos); err != nil {
			logger.Infof("⚠️ Failed to write ZIP entry for position %d: %v", pos.ID, err)
			continue
		}
	}

	if err := zw.Close(); err != nil {
		SafeInternalError(c, "Close ZIP writer", err)
		return
	}

	c.Header("Content-Disposition", "attachment; filename=\"position-prompts.zip\"")
	c.Data(http.StatusOK, "application/zip", buf.Bytes())
}

func (s *Server) writePositionPromptZipEntry(zw *zip.Writer, pos *store.TraderPosition) error {
	entryTimeStr := time.UnixMilli(pos.EntryTime).Format("2006-01-02_15-04-05")
	var exitTimeStr string
	if pos.ExitTime > 0 {
		exitTimeStr = time.UnixMilli(pos.ExitTime).Format("2006-01-02_15-04-05")
	} else {
		exitTimeStr = "OPEN"
	}

	filename := fmt.Sprintf("%s_%s_%s.txt", pos.Symbol, entryTimeStr, exitTimeStr)
	w, err := zw.Create(filename)
	if err != nil {
		return err
	}

	var content bytes.Buffer
	content.WriteString("========================================\n")
	content.WriteString(fmt.Sprintf("币种: %s\n", pos.Symbol))
	content.WriteString(fmt.Sprintf("方向: %s\n", pos.Side))
	content.WriteString(fmt.Sprintf("开仓时间: %s\n", time.UnixMilli(pos.EntryTime).Format("2006-01-02 15:04:05")))
	if pos.ExitTime > 0 {
		content.WriteString(fmt.Sprintf("平仓时间: %s\n", time.UnixMilli(pos.ExitTime).Format("2006-01-02 15:04:05")))
	} else {
		content.WriteString("平仓时间: 未平仓\n")
	}
	content.WriteString("========================================\n\n")

	// Open decision
	openDecision, err := s.store.Decision().GetLatestDecisionBefore(pos.TraderID, time.UnixMilli(pos.EntryTime))
	if err != nil {
		logger.Infof("⚠️ Failed to get open decision for position %d: %v", pos.ID, err)
	}
	content.WriteString("【开仓 AI 决策】\n")
	if openDecision != nil {
		content.WriteString(fmt.Sprintf("决策时间: %s\n", openDecision.Timestamp.Format("2006-01-02 15:04:05")))
		content.WriteString("\n--- System Prompt ---\n")
		content.WriteString(openDecision.SystemPrompt)
		content.WriteString("\n\n--- User Prompt ---\n")
		content.WriteString(openDecision.InputPrompt)
		content.WriteString("\n\n--- AI 思维链 (CoT) ---\n")
		content.WriteString(openDecision.CoTTrace)
	} else {
		content.WriteString("未找到对应的 AI 决策记录。\n")
	}
	content.WriteString("\n\n========================================\n\n")

	// Close decision
	content.WriteString("【平仓 AI 决策】\n")
	if pos.Status == "OPEN" {
		content.WriteString("仓位尚未平仓，无平仓决策。\n")
	} else if pos.ExitTime > 0 {
		closeDecision, err := s.store.Decision().GetLatestDecisionBefore(pos.TraderID, time.UnixMilli(pos.ExitTime))
		if err != nil {
			logger.Infof("⚠️ Failed to get close decision for position %d: %v", pos.ID, err)
		}
		if closeDecision != nil {
			content.WriteString(fmt.Sprintf("决策时间: %s\n", closeDecision.Timestamp.Format("2006-01-02 15:04:05")))
			content.WriteString("\n--- System Prompt ---\n")
			content.WriteString(closeDecision.SystemPrompt)
			content.WriteString("\n\n--- User Prompt ---\n")
			content.WriteString(closeDecision.InputPrompt)
			content.WriteString("\n\n--- AI 思维链 (CoT) ---\n")
			content.WriteString(closeDecision.CoTTrace)
		} else {
			content.WriteString(fmt.Sprintf("本次平仓可能由规则触发（close_reason=%s），未找到对应的 AI 决策记录。\n", pos.CloseReason))
		}
	}
	content.WriteString("\n\n========================================\n")

	_, err = w.Write(content.Bytes())
	return err
}
