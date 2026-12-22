package papertrading

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"gorm.io/gorm"
)

// maxNumber limits quantities, prices and amounts, so that no calculation overflows.
const maxNumber = 1e12

// oldestDate is the first date of a trade that the store accepts.
var oldestDate = time.Date(1900, 1, 1, 0, 0, 0, 0, time.UTC)

// TradeUpdate holds the fields to change. A nil field stays as it is.
type TradeUpdate struct {
	InstrumentID    *uint
	Type            *TradeType
	Date            *time.Time
	Quantity, Price *float64
}

func tradeFromDB(in dbTrade) Trade {
	return Trade{
		ID: in.ID, ScenarioID: in.ScenarioID, InstrumentID: in.InstrumentID, Type: TradeType(in.Type),
		Date: in.Date.UTC(), Quantity: in.Quantity, Price: in.Price,
	}
}

func tradeToDB(in Trade) dbTrade {
	return dbTrade{
		ID: in.ID, ScenarioID: in.ScenarioID, InstrumentID: in.InstrumentID, Type: string(in.Type),
		Date: in.Date, Quantity: in.Quantity, Price: in.Price,
	}
}

func validNumber(v float64) bool { return v > 0 && v <= maxNumber } // false for NaN too

func (s *Store) checkDate(date time.Time) error {
	if date.IsZero() {
		return ValidationError("the date is required")
	}
	if date.Before(oldestDate) {
		return ValidationError("the date is too old")
	}
	if date.After(latestDay(s.now())) {
		return ValidationError("the date cannot be in the future")
	}
	return nil
}

func (s *Store) checkTrade(ctx context.Context, t Trade) error {
	if t.Type != Buy && t.Type != Sell {
		return ValidationError(fmt.Sprintf("unknown trade type %q", t.Type))
	}
	if !validNumber(t.Quantity) {
		return ValidationError("the number of shares must be greater than 0, and at most 1e12")
	}
	if !validNumber(t.Price) {
		return ValidationError("the price must be greater than 0, and at most 1e12")
	}
	if err := s.checkDate(t.Date); err != nil {
		return err
	}
	_, err := s.instrument(ctx, t.InstrumentID)
	return err
}

// instrument returns a ValidationError for a missing or deleted instrument.
func (s *Store) instrument(ctx context.Context, id uint) (Instrument, error) {
	inst, found, err := s.market.Instrument(ctx, id)
	if err != nil {
		return Instrument{}, fmt.Errorf("failed to get instrument %d: %w", id, err)
	}
	if !found {
		return Instrument{}, ValidationError("the instrument does not exist")
	}
	return inst, nil
}

func listTradesOf(ctx context.Context, db *gorm.DB, scenarioID uint) ([]Trade, error) {
	var rows []dbTrade
	if err := db.WithContext(ctx).Where("scenario_id = ?", scenarioID).Order("date DESC, id DESC").Find(&rows).Error; err != nil {
		return nil, fmt.Errorf("failed to list the trades of scenario %d: %w", scenarioID, err)
	}
	out := make([]Trade, len(rows))
	for i, row := range rows {
		out[i] = tradeFromDB(row)
	}
	return out, nil
}

// ListTrades returns the trades of a scenario, the newest first.
func (s *Store) ListTrades(ctx context.Context, scenarioID uint) ([]Trade, error) {
	if _, err := s.getScenario(ctx, scenarioID); err != nil {
		return nil, err
	}
	return listTradesOf(ctx, s.db, scenarioID)
}

func (s *Store) getTrade(ctx context.Context, scenarioID, tradeID uint) (Trade, error) {
	var row dbTrade
	err := s.db.WithContext(ctx).First(&row, "id = ? AND scenario_id = ?", tradeID, scenarioID).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return Trade{}, ErrTradeNotFound
	}
	if err != nil {
		return Trade{}, fmt.Errorf("failed to get trade %d: %w", tradeID, err)
	}
	return tradeFromDB(row), nil
}

func (s *Store) CreateTrade(ctx context.Context, scenarioID uint, t Trade) (Trade, error) {
	if _, err := s.getScenario(ctx, scenarioID); err != nil {
		return Trade{}, err
	}
	if err := s.checkTrade(ctx, t); err != nil {
		return Trade{}, err
	}
	t.ID, t.ScenarioID = 0, scenarioID
	row := tradeToDB(t)
	err := s.changeTrades(ctx, scenarioID, []uint{t.InstrumentID}, func(tx *gorm.DB) error {
		return tx.Create(&row).Error
	})
	if err != nil {
		return Trade{}, err
	}
	return tradeFromDB(row), nil
}

func (s *Store) UpdateTrade(ctx context.Context, scenarioID, tradeID uint, u TradeUpdate) (Trade, error) {
	old, err := s.getTrade(ctx, scenarioID, tradeID)
	if err != nil {
		return Trade{}, err
	}
	changed := old
	setIfSent(&changed.InstrumentID, u.InstrumentID)
	setIfSent(&changed.Type, u.Type)
	setIfSent(&changed.Date, u.Date)
	setIfSent(&changed.Quantity, u.Quantity)
	setIfSent(&changed.Price, u.Price)
	if err := s.checkTrade(ctx, changed); err != nil {
		return Trade{}, err
	}
	row := tradeToDB(changed)
	err = s.changeTrades(ctx, scenarioID, []uint{old.InstrumentID, changed.InstrumentID}, func(tx *gorm.DB) error {
		return tx.Model(&dbTrade{}).Where("id = ?", tradeID).
			Select("InstrumentID", "Type", "Date", "Quantity", "Price").Updates(&row).Error
	})
	if err != nil {
		return Trade{}, err
	}
	return changed, nil
}

func setIfSent[T any](target, sent *T) {
	if sent != nil {
		*target = *sent
	}
}

func (s *Store) DeleteTrade(ctx context.Context, scenarioID, tradeID uint) error {
	old, err := s.getTrade(ctx, scenarioID, tradeID)
	if err != nil {
		return err
	}
	return s.changeTrades(ctx, scenarioID, []uint{old.InstrumentID}, func(tx *gorm.DB) error {
		return tx.Where("id = ?", tradeID).Delete(&dbTrade{}).Error
	})
}

// changeTrades runs write in a transaction, and undoes it when a sell of one of the instruments then has more shares
// than are held. An instrument with such a sell before the write is not checked: a split change can cause it, and the
// user needs several steps to repair it.
//
// It reads the market data before the transaction, which has a write as its first statement: in SQLite, a transaction
// that starts with a read cannot write after another connection has committed.
func (s *Store) changeTrades(ctx context.Context, scenarioID uint, instrumentIDs []uint, write func(tx *gorm.DB) error) error {
	before, err := listTradesOf(ctx, s.db, scenarioID)
	if err != nil {
		return err
	}
	check := map[uint]SplitFactor{}
	for _, id := range instrumentIDs {
		factor, err := s.market.SplitFactor(ctx, id)
		if err != nil {
			return fmt.Errorf("failed to get the splits of instrument %d: %w", id, err)
		}
		if _, err := replay(tradesOf(before, id), factor, latestDay(s.now())); err == nil {
			check[id] = factor
		}
	}
	err = s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := write(tx); err != nil {
			return fmt.Errorf("failed to change the trades of scenario %d: %w", scenarioID, err)
		}
		after, err := listTradesOf(ctx, tx, scenarioID)
		if err != nil {
			return err
		}
		for id, factor := range check {
			if _, err := replay(tradesOf(after, id), factor, latestDay(s.now())); err != nil {
				return err
			}
		}
		return nil
	})
	return s.nameOversold(ctx, err)
}

// nameOversold adds the symbol to an OversoldError, and returns other errors as they are.
func (s *Store) nameOversold(ctx context.Context, err error) error {
	var oversold *OversoldError
	if !errors.As(err, &oversold) {
		return err
	}
	inst, found, instErr := s.market.Instrument(ctx, oversold.InstrumentID)
	if instErr != nil {
		return errors.Join(err, instErr)
	}
	oversold.Symbol = deletedSymbol
	if found {
		oversold.Symbol = inst.Symbol
	}
	return oversold
}

// deletedSymbol stands for the symbol of an instrument that was deleted.
const deletedSymbol = "Deleted instrument"

func tradesOf(trades []Trade, instrumentID uint) []Trade {
	return slices.DeleteFunc(slices.Clone(trades), func(t Trade) bool { return t.InstrumentID != instrumentID })
}

// SuggestPrice returns the last close on or before the date, at most 7 days old, in the shares of the date. The bool is
// false, without an error, when there is none.
func (s *Store) SuggestPrice(ctx context.Context, instrumentID uint, date time.Time) (Quote, bool, error) {
	inst, err := s.instrument(ctx, instrumentID)
	if err != nil {
		return Quote{}, false, err
	}
	closes, err := s.market.Closes(ctx, inst.Symbol)
	if err != nil {
		return Quote{}, false, fmt.Errorf("failed to get the prices of %s: %w", inst.Symbol, err)
	}
	q, found := series(closes).within(date, maxQuoteAge)
	if !found {
		return Quote{}, false, nil
	}
	factor, err := s.market.SplitFactor(ctx, instrumentID)
	if err != nil {
		return Quote{}, false, fmt.Errorf("failed to get the splits of %s: %w", inst.Symbol, err)
	}
	q.Value /= factor(q.Date, date)
	return q, true, nil
}
