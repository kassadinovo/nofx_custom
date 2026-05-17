package market

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"
	"nofx/logger"
)

const (
	binanceFuturesWSBaseURL = "wss://fstream.binance.com/stream?streams="
	wsKlineCacheSize        = 500
	defaultMaxStaleness     = 2 * time.Minute
)

type wsKlineCache struct {
	klines     []Kline
	lastUpdate time.Time
}

// WSKlineManager manages WebSocket kline connections to Binance Futures.
// It maintains an in-memory cache and falls back to REST when cache is stale.
type WSKlineManager struct {
	mu            sync.RWMutex
	subscriptions map[string]bool // key: "SYMBOL_interval"
	caches        map[string]*wsKlineCache
	conn          *websocket.Conn
	dialer        *websocket.Dialer
}

var (
	wsKlineInstance *WSKlineManager
	wsKlineOnce     sync.Once
)

// GetWSKlineManager returns the singleton WebSocket kline manager.
func GetWSKlineManager() *WSKlineManager {
	wsKlineOnce.Do(func() {
		wsKlineInstance = &WSKlineManager{
			subscriptions: make(map[string]bool),
			caches:        make(map[string]*wsKlineCache),
			dialer: &websocket.Dialer{
				Proxy:            http.ProxyFromEnvironment,
				HandshakeTimeout: 10 * time.Second,
			},
		}
		go wsKlineInstance.run()
	})
	return wsKlineInstance
}

// BatchSubscribe registers multiple symbol/interval pairs in one shot.
// Reconnects the WebSocket only once if new pairs were added.
func (m *WSKlineManager) BatchSubscribe(pairs []struct{ Symbol, Interval string }) {
	m.mu.Lock()
	changed := false
	for _, p := range pairs {
		key := cacheKey(p.Symbol, p.Interval)
		if !m.subscriptions[key] {
			m.subscriptions[key] = true
			changed = true
		}
	}
	conn := m.conn
	m.mu.Unlock()

	for _, p := range pairs {
		go m.bootstrap(p.Symbol, p.Interval)
	}

	if changed && conn != nil {
		conn.Close()
	}
}

// Unsubscribe removes a symbol/interval pair and its cache.
func (m *WSKlineManager) Unsubscribe(symbol, interval string) {
	key := cacheKey(symbol, interval)
	m.mu.Lock()
	if !m.subscriptions[key] {
		m.mu.Unlock()
		return
	}
	delete(m.subscriptions, key)
	delete(m.caches, key)
	conn := m.conn
	m.mu.Unlock()

	if conn != nil {
		conn.Close()
	}
}

// GetKlines returns cached klines if fresh and sufficient.
// maxStaleness controls how old the cache can be before it's considered stale.
func (m *WSKlineManager) GetKlines(symbol, interval string, limit int, maxStaleness time.Duration) ([]Kline, error) {
	if maxStaleness <= 0 {
		maxStaleness = defaultMaxStaleness
	}

	key := cacheKey(symbol, interval)
	m.mu.RLock()
	cache, ok := m.caches[key]
	m.mu.RUnlock()

	if !ok || cache == nil {
		return nil, fmt.Errorf("no WS cache for %s %s", symbol, interval)
	}
	if time.Since(cache.lastUpdate) > maxStaleness {
		return nil, fmt.Errorf("WS cache stale for %s %s (last update %s ago)", symbol, interval, time.Since(cache.lastUpdate).Round(time.Second))
	}
	if len(cache.klines) < limit {
		return nil, fmt.Errorf("WS cache insufficient for %s %s: got %d want %d", symbol, interval, len(cache.klines), limit)
	}

	start := len(cache.klines) - limit
	if start < 0 {
		start = 0
	}
	result := make([]Kline, len(cache.klines)-start)
	copy(result, cache.klines[start:])
	return result, nil
}

func (m *WSKlineManager) bootstrap(symbol, interval string) {
	key := cacheKey(symbol, interval)
	m.mu.RLock()
	cache, ok := m.caches[key]
	m.mu.RUnlock()
	if ok && len(cache.klines) >= 10 {
		return
	}

	client := NewAPIClient()
	klines, err := client.GetKlines(symbol, interval, wsKlineCacheSize)
	if err != nil {
		logger.Warnf("WS kline bootstrap failed for %s %s: %v", symbol, interval, err)
		return
	}

	m.mu.Lock()
	m.caches[key] = &wsKlineCache{
		klines:     klines,
		lastUpdate: time.Now(),
	}
	m.mu.Unlock()
	logger.Infof("WS kline bootstrapped %d klines for %s %s", len(klines), symbol, interval)
}

func (m *WSKlineManager) run() {
	for {
		m.mu.RLock()
		subs := make([]string, 0, len(m.subscriptions))
		for k := range m.subscriptions {
			subs = append(subs, k)
		}
		m.mu.RUnlock()

		if len(subs) == 0 {
			time.Sleep(5 * time.Second)
			continue
		}

		err := m.connectAndRead(subs)
		if err != nil {
			logger.Warnf("WS kline connection error: %v, reconnecting in 5s", err)
			time.Sleep(5 * time.Second)
		}
	}
}

func (m *WSKlineManager) connectAndRead(subs []string) error {
	streamNames := make([]string, len(subs))
	for i, key := range subs {
		parts := strings.SplitN(key, "_", 2)
		symbol := parts[0]
		interval := parts[1]
		streamNames[i] = strings.ToLower(symbol) + "@kline_" + interval
	}

	url := binanceFuturesWSBaseURL + strings.Join(streamNames, "/")
	conn, _, err := m.dialer.Dial(url, nil)
	if err != nil {
		return fmt.Errorf("dial %s: %w", url, err)
	}

	m.mu.Lock()
	m.conn = conn
	m.mu.Unlock()

	for {
		_, message, err := conn.ReadMessage()
		if err != nil {
			m.mu.Lock()
			if m.conn == conn {
				m.conn = nil
			}
			m.mu.Unlock()
			return err
		}

		m.handleMessage(message)
	}
}

func (m *WSKlineManager) handleMessage(message []byte) {
	var msg struct {
		Stream string `json:"stream"`
		Data   struct {
			K struct {
				T  int64  `json:"t"`
				T2 int64  `json:"T"`
				O  string `json:"o"`
				H  string `json:"h"`
				L  string `json:"l"`
				C  string `json:"c"`
				V  string `json:"v"`
				X  bool   `json:"x"`
			} `json:"k"`
		} `json:"data"`
	}

	if err := json.Unmarshal(message, &msg); err != nil {
		return
	}

	parts := strings.Split(msg.Stream, "@")
	if len(parts) != 2 {
		return
	}
	symbol := strings.ToUpper(parts[0])
	intervalParts := strings.Split(parts[1], "_")
	if len(intervalParts) != 2 {
		return
	}
	interval := intervalParts[1]
	key := cacheKey(symbol, interval)

	open, _ := strconv.ParseFloat(msg.Data.K.O, 64)
	high, _ := strconv.ParseFloat(msg.Data.K.H, 64)
	low, _ := strconv.ParseFloat(msg.Data.K.L, 64)
	closeP, _ := strconv.ParseFloat(msg.Data.K.C, 64)
	volume, _ := strconv.ParseFloat(msg.Data.K.V, 64)

	kline := Kline{
		OpenTime:  msg.Data.K.T,
		CloseTime: msg.Data.K.T2,
		Open:      open,
		High:      high,
		Low:       low,
		Close:     closeP,
		Volume:    volume,
	}

	m.mu.Lock()
	cache, ok := m.caches[key]
	if !ok {
		cache = &wsKlineCache{klines: []Kline{}}
		m.caches[key] = cache
	}

	if len(cache.klines) > 0 && cache.klines[len(cache.klines)-1].OpenTime == kline.OpenTime {
		cache.klines[len(cache.klines)-1] = kline
	} else {
		cache.klines = append(cache.klines, kline)
	}

	if len(cache.klines) > wsKlineCacheSize {
		cache.klines = cache.klines[len(cache.klines)-wsKlineCacheSize:]
	}

	cache.lastUpdate = time.Now()
	m.mu.Unlock()
}

func cacheKey(symbol, interval string) string {
	return strings.ToUpper(symbol) + "_" + interval
}
