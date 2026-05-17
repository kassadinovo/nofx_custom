package store

import (
	"time"

	"gorm.io/gorm"
)

// CalcDebugRecord stores input/output snapshots of complex calculation functions
// for offline verification. Enabled via StrategyConfig.EnableCalcDebug.
type CalcDebugRecord struct {
	ID           uint      `gorm:"primaryKey;autoIncrement" json:"id"`
	TraderID     string    `gorm:"index;not null" json:"trader_id"`
	CycleNumber  int       `gorm:"index" json:"cycle_number"`
	FunctionName string    `gorm:"not null" json:"function_name"`
	Symbol       string    `gorm:"index" json:"symbol"`
	Timeframe    string    `json:"frame"`
	InputParams  string    `gorm:"type:text" json:"input_params"`  // JSON
	OutputValues string    `gorm:"type:text" json:"output_values"` // JSON
	KlineSnapshot string   `gorm:"type:text" json:"kline_snapshot"` // JSON — last N OHLCV for re-verification
	CreatedAt    time.Time `json:"created_at"`
}

func (CalcDebugRecord) TableName() string { return "calc_debug_logs" }

type CalcDebugStore struct {
	db *gorm.DB
}

func NewCalcDebugStore(db *gorm.DB) *CalcDebugStore {
	return &CalcDebugStore{db: db}
}

func (s *CalcDebugStore) initTables() error {
	return s.db.AutoMigrate(&CalcDebugRecord{})
}

// Save persists a single debug record.
func (s *CalcDebugStore) Save(record *CalcDebugRecord) error {
	return s.db.Create(record).Error
}

// SaveBatch persists multiple debug records in one transaction.
func (s *CalcDebugStore) SaveBatch(records []*CalcDebugRecord) error {
	if len(records) == 0 {
		return nil
	}
	return s.db.CreateInBatches(records, 100).Error
}

// GetByTraderAndCycle retrieves debug records for a specific trader and cycle.
func (s *CalcDebugStore) GetByTraderAndCycle(traderID string, cycleNumber int) ([]CalcDebugRecord, error) {
	var records []CalcDebugRecord
	err := s.db.Where("trader_id = ? AND cycle_number = ?", traderID, cycleNumber).
		Order("id ASC").Find(&records).Error
	return records, err
}

// GetByFunction retrieves recent debug records for a specific function.
func (s *CalcDebugStore) GetByFunction(functionName string, limit int) ([]CalcDebugRecord, error) {
	var records []CalcDebugRecord
	err := s.db.Where("function_name = ?", functionName).
		Order("id DESC").Limit(limit).Find(&records).Error
	return records, err
}

// DeleteOlderThan deletes debug records older than the given duration.
func (s *CalcDebugStore) DeleteOlderThan(d time.Duration) (int64, error) {
	cutoff := time.Now().Add(-d)
	result := s.db.Where("created_at < ?", cutoff).Delete(&CalcDebugRecord{})
	return result.RowsAffected, result.Error
}
