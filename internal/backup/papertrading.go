package backup

import (
	"context"
	"fmt"
	"time"

	"github.com/andresbott/etna/internal/papertrading"
)

const paperTradingFile = "paper_trading.json"

type scenarioV1 struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	Trades      []paperTradeV1 `json:"trades"` // the oldest first
}

type paperTradeV1 struct {
	InstrumentID uint    `json:"instrumentId"`
	Type         string  `json:"type"`
	Date         string  `json:"date"` // a day, 2006-01-02
	Quantity     float64 `json:"quantity"`
	Price        float64 `json:"price"`
}

func writePaperTrading(ctx context.Context, zw *zipWriter, store *papertrading.Store) error {
	jsonData := []scenarioV1{}
	if store == nil {
		return zw.writeJSONFile(paperTradingFile, jsonData)
	}
	scenarios, err := store.Export(ctx)
	if err != nil {
		return err
	}
	for _, sc := range scenarios {
		item := scenarioV1{Name: sc.Scenario.Name, Description: sc.Scenario.Description, Trades: make([]paperTradeV1, len(sc.Trades))}
		for i, t := range sc.Trades {
			item.Trades[i] = paperTradeV1{
				InstrumentID: t.InstrumentID, Type: string(t.Type), Date: t.Date.Format(time.DateOnly), Quantity: t.Quantity, Price: t.Price,
			}
		}
		jsonData = append(jsonData, item)
	}
	return zw.writeJSONFile(paperTradingFile, jsonData)
}

// checkScenarios refuses scenarios that the store cannot have. A sell of more shares than held is no damage: a split
// that came later can cause it.
func checkScenarios(scenarios []scenarioV1) error {
	names := map[string]bool{}
	for i, sc := range scenarios {
		if sc.Name == "" {
			return fmt.Errorf("scenario %d has no name", i+1)
		}
		if names[sc.Name] {
			return fmt.Errorf("two scenarios have the name %q", sc.Name)
		}
		names[sc.Name] = true
		for j, t := range sc.Trades {
			if problem := t.problem(); problem != "" {
				return fmt.Errorf("trade %d of the scenario %q has %s", j+1, sc.Name, problem)
			}
		}
	}
	return nil
}

// problem returns what is wrong with a trade, or an empty text.
func (t paperTradeV1) problem() string {
	if t.InstrumentID == 0 {
		return "no instrument"
	}
	switch papertrading.TradeType(t.Type) {
	case papertrading.Buy, papertrading.Sell:
	default:
		return fmt.Sprintf("the unknown type %q", t.Type)
	}
	if date, err := time.Parse(time.DateOnly, t.Date); err != nil || !papertrading.ValidDate(date) {
		return fmt.Sprintf("the invalid date %q", t.Date)
	}
	if !papertrading.ValidNumber(t.Quantity) {
		return fmt.Sprintf("the invalid quantity %g", t.Quantity)
	}
	if !papertrading.ValidNumber(t.Price) {
		return fmt.Sprintf("the invalid price %g", t.Price)
	}
	return ""
}

func importPaperTrading(ctx context.Context, store *papertrading.Store, scenarios []scenarioV1, m importMaps) error {
	if store == nil {
		return nil
	}
	for _, sc := range scenarios {
		in := papertrading.ScenarioTrades{
			Scenario: papertrading.Scenario{Name: sc.Name, Description: sc.Description},
			Trades:   make([]papertrading.Trade, len(sc.Trades)),
		}
		for i, t := range sc.Trades {
			date, err := time.Parse(time.DateOnly, t.Date)
			if err != nil {
				return invalidBackup(err)
			}
			in.Trades[i] = papertrading.Trade{
				InstrumentID: m.instrument(t.InstrumentID), Type: papertrading.TradeType(t.Type), Date: date, Quantity: t.Quantity, Price: t.Price,
			}
		}
		if err := store.Restore(ctx, in); err != nil {
			return fmt.Errorf("failed to restore the scenario %q: %w", sc.Name, err)
		}
	}
	return nil
}
