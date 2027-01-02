package backup

import (
	"errors"

	"gorm.io/gorm"

	"github.com/andresbott/etna/internal/accounting"
	"github.com/andresbott/etna/internal/appsettings"
	"github.com/andresbott/etna/internal/csvimport"
	"github.com/andresbott/etna/internal/filestore"
	"github.com/andresbott/etna/internal/marketdata"
	"github.com/andresbott/etna/internal/papertrading"
	"github.com/andresbott/etna/internal/taskrunner"
	"github.com/andresbott/etna/internal/toolsdata"
)

// Stores holds the stores that are part of a backup, and the database that all of them use.
type Stores struct {
	DB         *gorm.DB
	Accounting *accounting.Store
	MarketData *marketdata.Store
	// AccountingMarketData adapts MarketData for the accounting store. A transaction needs it to bind both to itself.
	AccountingMarketData func(*marketdata.Store) accounting.MarketData
	CSVImport            *csvimport.Store
	Files                *filestore.Store          // optional
	ToolsData            *toolsdata.Store          // optional
	Schedules            *taskrunner.ScheduleStore // optional
	PaperTrading         *papertrading.Store       // optional
	Settings             *appsettings.Store        // optional
}

func (s Stores) validate() error {
	if s.DB == nil {
		return errors.New("database was not initialized")
	}
	if s.Accounting == nil {
		return errors.New("finance store was not initialized")
	}
	if s.MarketData == nil {
		return errors.New("market data store was not initialized")
	}
	if s.AccountingMarketData == nil {
		return errors.New("market data adapter was not initialized")
	}
	if s.CSVImport == nil {
		return errors.New("csv import store was not initialized")
	}
	return nil
}

// withTx returns the stores bound to tx. It reads the database, so a transaction that writes must do
// its first write before this call: in SQLite, a transaction that starts with a read cannot write
// after another connection has committed.
func (s Stores) withTx(tx *gorm.DB) (Stores, error) {
	marketData, err := s.MarketData.WithTx(tx)
	if err != nil {
		return Stores{}, err
	}
	finance, err := s.Accounting.WithTx(tx, s.AccountingMarketData(marketData))
	if err != nil {
		return Stores{}, err
	}
	bound := Stores{
		DB:                   tx,
		Accounting:           finance,
		MarketData:           marketData,
		AccountingMarketData: s.AccountingMarketData,
		CSVImport:            s.CSVImport.WithTx(tx),
	}
	if s.Files != nil {
		bound.Files = s.Files.WithTx(tx)
	}
	if s.ToolsData != nil {
		bound.ToolsData = s.ToolsData.WithTx(tx)
	}
	if s.Schedules != nil {
		bound.Schedules = s.Schedules.WithTx(tx)
	}
	if s.PaperTrading != nil {
		bound.PaperTrading = s.PaperTrading.WithTx(tx)
	}
	if s.Settings != nil {
		bound.Settings = s.Settings.WithTx(tx)
	}
	return bound, nil
}
