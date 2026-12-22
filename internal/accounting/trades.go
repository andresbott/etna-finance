package accounting

import (
	"context"
	"errors"
	"fmt"
	"math"
	"slices"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// ---------------------------------------------------------------------------
// Trades
// ---------------------------------------------------------------------------

type TradeType int

const (
	BuyTrade         TradeType = 1
	SellTrade        TradeType = 2
	GrantTrade       TradeType = 3
	TransferOutTrade TradeType = 4
	TransferInTrade  TradeType = 5
	ForfeitTrade     TradeType = 6
)

// dbTrade records a single stock operation (buy, sell, or grant).
// Fees are tracked as expense entries in db_entries (same transaction_id).
// FX rate is not stored — derivable from the data.
type dbTrade struct {
	ID            uint      `gorm:"primaryKey"`
	TransactionID uint      `gorm:"not null;index"`
	AccountID     uint      `gorm:"not null;index"`
	InstrumentID  uint      `gorm:"not null;index"`
	TradeType     TradeType `gorm:"not null"`
	Quantity      float64   `gorm:"not null"`
	PricePerShare float64
	TotalAmount   float64
	Currency      string
	Date          time.Time `gorm:"not null;index"`
	CreatedAt     time.Time
	UpdatedAt     time.Time
}

type Trade struct {
	ID            uint
	TransactionID uint
	AccountID     uint
	InstrumentID  uint
	TradeType     TradeType
	Quantity      float64
	PricePerShare float64
	TotalAmount   float64
	Currency      string
	Date          time.Time
}

type ListTradesOpts struct {
	AccountID    uint
	InstrumentID uint
	StartDate    time.Time
	EndDate      time.Time
}

func tradeFromDb(t dbTrade) Trade {
	return Trade{
		ID:            t.ID,
		TransactionID: t.TransactionID,
		AccountID:     t.AccountID,
		InstrumentID:  t.InstrumentID,
		TradeType:     t.TradeType,
		Quantity:      t.Quantity,
		PricePerShare: t.PricePerShare,
		TotalAmount:   t.TotalAmount,
		Currency:      t.Currency,
		Date:          t.Date,
	}
}

// createTrade stores a buy or grant trade with its lot, and updates the position. splits are the active splits of the
// instrument.
func (store *Store) createTrade(ctx context.Context, tx *gorm.DB, splits []Split, trade dbTrade) error {
	if trade.TradeType != BuyTrade && trade.TradeType != GrantTrade {
		return fmt.Errorf("createTrade stores only buys and grants, not trade type %d", trade.TradeType)
	}
	if err := tx.WithContext(ctx).Create(&trade).Error; err != nil {
		return fmt.Errorf("failed to create trade: %w", err)
	}

	costPerShare := 0.0
	if trade.Quantity > 0 {
		costPerShare = trade.TotalAmount / trade.Quantity
	}
	lot := dbLot{
		TradeID:      trade.ID,
		AccountID:    trade.AccountID,
		InstrumentID: trade.InstrumentID,
		OpenDate:     trade.Date,
		Quantity:     trade.Quantity,
		OriginalQty:  trade.Quantity,
		CostPerShare: costPerShare,
		CostBasis:    trade.TotalAmount,
		Status:       LotOpen,
		EntryQty:     trade.Quantity,
		EntryDate:    trade.Date,
	}
	if err := tx.WithContext(ctx).Create(&lot).Error; err != nil {
		return fmt.Errorf("failed to create lot for trade: %w", err)
	}

	// Update position
	if err := store.updatePosition(ctx, tx, splits, trade.AccountID, trade.InstrumentID); err != nil {
		return fmt.Errorf("failed to update position: %w", err)
	}

	return nil
}

func (store *Store) GetTrade(ctx context.Context, id uint) (Trade, error) {
	var trade dbTrade
	if err := store.db.WithContext(ctx).Where("id = ?", id).First(&trade).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return Trade{}, errors.New("trade not found")
		}
		return Trade{}, err
	}
	return tradeFromDb(trade), nil
}

func (store *Store) ListTrades(ctx context.Context, opts ListTradesOpts) ([]Trade, error) {
	db := store.db.WithContext(ctx).Table("db_trades")

	if opts.AccountID != 0 {
		db = db.Where("account_id = ?", opts.AccountID)
	}
	if opts.InstrumentID != 0 {
		db = db.Where("instrument_id = ?", opts.InstrumentID)
	}
	if !opts.StartDate.IsZero() {
		db = db.Where("date >= ?", opts.StartDate)
	}
	if !opts.EndDate.IsZero() {
		db = db.Where("date <= ?", endOfDay(opts.EndDate))
	}

	db = db.Order("date ASC")

	var trades []dbTrade
	if err := db.Find(&trades).Error; err != nil {
		return nil, err
	}

	result := make([]Trade, len(trades))
	for i, t := range trades {
		result[i] = tradeFromDb(t)
	}
	return result, nil
}

// restoreSellTradeLots restores the quantity of each lot consumed by a sell trade,
// reversing the FIFO allocation so the lots are available again.
func restoreSellTradeLots(ctx context.Context, tx *gorm.DB, tradeID uint) error {
	var disposals []dbLotDisposal
	if err := tx.WithContext(ctx).Where("sell_trade_id = ?", tradeID).Find(&disposals).Error; err != nil {
		return err
	}
	for _, d := range disposals {
		var lot dbLot
		if err := tx.WithContext(ctx).Where("id = ?", d.LotID).First(&lot).Error; err != nil {
			return fmt.Errorf("failed to find lot %d for restoration: %w", d.LotID, err)
		}
		lot.Quantity += d.Quantity
		lot.CostBasis = roundMoney(lot.Quantity * lot.CostPerShare)
		lot.ClosedDate = nil
		if lot.Quantity >= lot.OriginalQty {
			lot.Status = LotOpen
		} else {
			lot.Status = LotPartial
		}
		if err := tx.WithContext(ctx).Save(&lot).Error; err != nil {
			return fmt.Errorf("failed to restore lot %d: %w", d.LotID, err)
		}
	}
	return nil
}

// deleteTrade removes a trade and its associated lots/disposals, then updates the position. splits must hold the splits
// of the instrument of the trade.
func (store *Store) deleteTrade(ctx context.Context, tx *gorm.DB, splits instrumentSplits, tradeID uint) error {
	var trade dbTrade
	if err := tx.WithContext(ctx).Where("id = ?", tradeID).First(&trade).Error; err != nil {
		return err
	}

	// For sell and forfeit trades: restore the quantity back to each lot consumed
	// before deleting the disposal records.
	if trade.TradeType == SellTrade || trade.TradeType == ForfeitTrade {
		if err := restoreSellTradeLots(ctx, tx, tradeID); err != nil {
			return err
		}
	}

	// Delete lot disposals referencing lots of this trade, or referencing this trade as sell
	if err := tx.WithContext(ctx).Where("sell_trade_id = ?", tradeID).Delete(&dbLotDisposal{}).Error; err != nil {
		return err
	}
	// Delete lot disposals from lots owned by this trade
	if err := tx.WithContext(ctx).
		Where("lot_id IN (?)", tx.Model(&dbLot{}).Select("id").Where("trade_id = ?", tradeID)).
		Delete(&dbLotDisposal{}).Error; err != nil {
		return err
	}

	// Delete lots created by this trade
	if err := tx.WithContext(ctx).Where("trade_id = ?", tradeID).Delete(&dbLot{}).Error; err != nil {
		return err
	}

	// Delete the trade
	if err := tx.WithContext(ctx).Where("id = ?", tradeID).Delete(&dbTrade{}).Error; err != nil {
		return err
	}

	// Update position
	return store.updatePosition(ctx, tx, splits[trade.InstrumentID], trade.AccountID, trade.InstrumentID)
}

// deleteTradesByTransactionID removes all trades (and cascading lots/disposals) for a transaction, and then runs the
// settle step for their instruments, see settleInstrument. Every delete and update of a stock transaction goes through
// it. splits must hold the splits of the instruments of its trades, see transactionSplits.
func (store *Store) deleteTradesByTransactionID(ctx context.Context, tx *gorm.DB, splits instrumentSplits, transactionID uint) error {
	var trades []dbTrade
	if err := tx.WithContext(ctx).Where("transaction_id = ?", transactionID).Order("id ASC").Find(&trades).Error; err != nil {
		return err
	}
	var instrumentIDs []uint
	for _, trade := range trades {
		if err := store.deleteTrade(ctx, tx, splits, trade.ID); err != nil {
			return err
		}
		if !slices.Contains(instrumentIDs, trade.InstrumentID) {
			instrumentIDs = append(instrumentIDs, trade.InstrumentID)
		}
	}
	for _, id := range instrumentIDs {
		if err := store.settleInstrument(ctx, tx, splits[id], id); err != nil {
			return err
		}
	}
	return nil
}

// ---------------------------------------------------------------------------
// Lots
// ---------------------------------------------------------------------------

type LotStatus int

const (
	LotOpen    LotStatus = 1
	LotPartial LotStatus = 2
	LotClosed  LotStatus = 3
)

// LotQtyEpsilon is the share-quantity tolerance used to treat residual amounts from
// floating-point accumulation as zero. Allocations/quantities at or below this are dust.
const LotQtyEpsilon = 0.0001

// dbLot holds the shares that one buy, grant, vest or transfer brought into an account. Quantity, OriginalQty and
// CostPerShare are in lot units: the shares of OpenDate, before the splits after it.
type dbLot struct {
	ID           uint      `gorm:"primaryKey"`
	TradeID      uint      `gorm:"not null;index"`
	AccountID    uint      `gorm:"not null;index"`
	InstrumentID uint      `gorm:"not null;index"`
	OpenDate     time.Time `gorm:"not null"`
	Quantity     float64   `gorm:"not null"`
	OriginalQty  float64   `gorm:"not null"`
	CostPerShare float64   `gorm:"not null"`
	CostBasis    float64   `gorm:"not null"`
	Status       LotStatus `gorm:"not null;default:1"`
	ClosedDate   *time.Time
	CreatedAt    time.Time
	// EntryQty is OriginalQty in the shares of EntryDate, as entered.
	EntryQty float64 `gorm:"not null;default:0"`
	// EntryDate is the open date of a buy, grant or vest lot, and the transfer date of a transfer-in lot.
	EntryDate time.Time
	// SourceLotID is the lot that a transfer-in lot came from, 0 for other lots.
	SourceLotID uint `gorm:"not null;default:0;index"`
	// ShortQty are the lot units that the disposals and transfers take beyond the lot.
	ShortQty float64 `gorm:"not null;default:0"`
}

// dbLotDisposal holds the shares that a sell, vest or forfeit took from a lot. Quantity is in lot units.
type dbLotDisposal struct {
	ID          uint    `gorm:"primaryKey"`
	LotID       uint    `gorm:"not null;index"`
	SellTradeID uint    `gorm:"not null;index"`
	Quantity    float64 `gorm:"not null"`
	Proceeds    float64
	RealizedGL  float64
	Date        time.Time `gorm:"not null"`
	// EntryQty is Quantity in the shares of Date, as entered.
	EntryQty float64 `gorm:"not null;default:0"`
}

type Lot struct {
	ID           uint
	TradeID      uint
	AccountID    uint
	InstrumentID uint
	OpenDate     time.Time
	Quantity     float64
	OriginalQty  float64
	CostPerShare float64
	CostBasis    float64
	Status       LotStatus
	ClosedDate   *time.Time
	ShortQty     float64 // lot units that the disposals and transfers take beyond the lot
}

type LotDisposal struct {
	ID          uint
	LotID       uint
	SellTradeID uint
	Quantity    float64
	Proceeds    float64
	RealizedGL  float64
	Date        time.Time
}

func lotFromDb(l dbLot) Lot {
	return Lot{
		ID:           l.ID,
		TradeID:      l.TradeID,
		AccountID:    l.AccountID,
		InstrumentID: l.InstrumentID,
		OpenDate:     l.OpenDate,
		Quantity:     l.Quantity,
		OriginalQty:  l.OriginalQty,
		CostPerShare: l.CostPerShare,
		CostBasis:    l.CostBasis,
		Status:       l.Status,
		ClosedDate:   l.ClosedDate,
		ShortQty:     l.ShortQty,
	}
}

// lotUnits converts a quantity in the shares of an operation date into the units of a lot. factor is the split factor
// from the open date of the lot to the operation date. A quantity that takes all shares of the lot gives exactly its
// rest, so that the division leaves no rounding error in the lot.
func lotUnits(quantity, factor float64, lot dbLot) float64 {
	if factor == 1 {
		return quantity
	}
	if math.Abs(quantity-lot.Quantity*factor) <= FloatError*quantity {
		return lot.Quantity
	}
	return quantity / factor
}

// dustTolerance returns how many shares of an operation of total shares are only a rounding error of the conversion
// between split units: 0.57 * 10, for example, is 5.6999999999999993 in floats. Without splits, nothing is converted
// and the tolerance is 0, so the shares are counted exactly as before splits existed.
func dustTolerance(splits []Split, total float64) float64 {
	if len(splits) == 0 {
		return 0
	}
	return FloatError * math.Abs(total)
}

// takeUpTo returns how many of the remaining shares of an operation it takes from a lot that has available of them: all
// remaining ones when the lot lacks no more than tolerance of them, so that no dust is left to take from the next lot.
func takeUpTo(available, remaining, tolerance float64) float64 {
	if available < remaining && remaining-available <= tolerance {
		return remaining
	}
	return math.Min(available, remaining)
}

// lotFactor returns the split factor that converts the units of a lot into the shares of date. splits are the active
// splits of the instrument of the lot.
func lotFactor(splits []Split, lot dbLot, date time.Time) float64 {
	return splitFactorBetween(splits, lot.OpenDate, date)
}

// openLots returns the open lots of an account and instrument, the oldest first, with the split factors from their open
// dates to date, and how many shares of date they have together. splits are the active splits of the instrument.
func openLots(ctx context.Context, tx *gorm.DB, splits []Split, accountID, instrumentID uint, date time.Time) ([]dbLot, []float64, float64, error) {
	var lots []dbLot
	if err := tx.WithContext(ctx).
		Where("account_id = ? AND instrument_id = ? AND status IN ?", accountID, instrumentID, []LotStatus{LotOpen, LotPartial}).
		Order("open_date ASC, id ASC").
		Find(&lots).Error; err != nil {
		return nil, nil, 0, err
	}
	factors := make([]float64, len(lots))
	available := 0.0
	for i, lot := range lots {
		factors[i] = lotFactor(splits, lot, date)
		available += lot.Quantity * factors[i]
	}
	return lots, factors, available, nil
}

// takeFromLot takes a quantity in lot units out of a lot and saves the lot. It closes the lot when none are left.
func takeFromLot(ctx context.Context, tx *gorm.DB, lot *dbLot, quantity float64, date time.Time) error {
	lot.Quantity -= quantity
	if lot.Quantity <= 0 {
		lot.Quantity = 0
		lot.Status = LotClosed
		lot.ClosedDate = &date
	} else {
		lot.Status = LotPartial
	}
	lot.CostBasis = roundMoney(lot.Quantity * lot.CostPerShare)
	if err := tx.WithContext(ctx).Save(lot).Error; err != nil {
		return fmt.Errorf("failed to update lot %d: %w", lot.ID, err)
	}
	return nil
}

// sellFromLot records that a sell took shares from a lot, and takes them out of the lot. quantity is in lot units and
// entryQty in the shares of the sell date. It returns the cost of the shares, rounded to cents.
func sellFromLot(ctx context.Context, tx *gorm.DB, lot *dbLot, quantity, entryQty, proceeds float64, date time.Time, sellTradeID uint) (float64, error) {
	cost := roundMoney(quantity * lot.CostPerShare)
	disposal := dbLotDisposal{
		LotID:       lot.ID,
		SellTradeID: sellTradeID,
		Quantity:    quantity,
		EntryQty:    entryQty,
		Proceeds:    proceeds,
		RealizedGL:  roundMoney(proceeds - cost),
		Date:        date,
	}
	if err := tx.WithContext(ctx).Create(&disposal).Error; err != nil {
		return 0, fmt.Errorf("failed to create lot disposal: %w", err)
	}
	if err := takeFromLot(ctx, tx, lot, quantity, date); err != nil {
		return 0, err
	}
	return cost, nil
}

// allocateLotsForSell allocates sell quantity against open/partial lots, the oldest first. sellQty is in the shares of
// the sell date, splits are the active splits of the instrument. Returns the total cost basis.
func allocateLotsForSell(ctx context.Context, tx *gorm.DB, splits []Split, accountID, instrumentID uint, sellQty, proceeds float64, sellDate time.Time, sellTradeID uint) (float64, error) {
	lots, factors, available, err := openLots(ctx, tx, splits, accountID, instrumentID, sellDate)
	if err != nil {
		return 0, err
	}
	tolerance := dustTolerance(splits, sellQty)
	if available < sellQty-tolerance {
		return 0, ValidationError("insufficient quantity for sell")
	}

	remaining := sellQty // in the shares of the sell date
	var totalCostBasis float64
	for i := range lots {
		if remaining <= LotQtyEpsilon {
			break
		}

		lot := &lots[i]
		allocQty := takeUpTo(lot.Quantity*factors[i], remaining, tolerance)
		// Skip dust allocations from floating-point accumulation: they create
		// meaningless disposal records that later block deletion of the source vest.
		if allocQty <= LotQtyEpsilon {
			remaining -= allocQty
			continue
		}
		allocProceeds := roundMoney(proceeds * (allocQty / sellQty))
		allocCost, err := sellFromLot(ctx, tx, lot, lotUnits(allocQty, factors[i], *lot), allocQty, allocProceeds, sellDate, sellTradeID)
		if err != nil {
			return 0, err
		}

		totalCostBasis += allocCost
		remaining -= allocQty
	}

	return totalCostBasis, nil
}

// LotSelection specifies an explicit lot and quantity for manual lot allocation.
type LotSelection struct {
	LotID    uint
	Quantity float64
}

// checkLotTotal makes sure that the selected lots have the shares of a new or edited sell.
func checkLotTotal(selections []LotSelection, sellQty float64) error {
	totalAllocated := 0.0
	for _, sel := range selections {
		totalAllocated += sel.Quantity
	}
	if math.Abs(totalAllocated-sellQty) > LotQtyEpsilon {
		return ValidationError(fmt.Sprintf(
			"manual lot allocation total (%.4f) does not equal sell quantity (%.4f)",
			totalAllocated, sellQty))
	}
	return nil
}

// loadLot returns the lot of a selection, or a ValidationError if it does not exist.
func loadLot(ctx context.Context, tx *gorm.DB, id uint) (dbLot, error) {
	var lot dbLot
	if err := tx.WithContext(ctx).Where("id = ?", id).First(&lot).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return dbLot{}, ValidationError(fmt.Sprintf("lot %d not found", id))
		}
		return dbLot{}, fmt.Errorf("failed to load lot %d: %w", id, err)
	}
	return lot, nil
}

// checkSelection returns the split factor from the open date of a selected lot to the operation date. The quantity of
// the selection is in the shares of that date. It returns a ValidationError if the lot is closed, or has fewer shares
// than the selection minus tolerance. splits are the active splits of the instrument of the lot.
func checkSelection(splits []Split, lot dbLot, sel LotSelection, tolerance float64, date time.Time) (float64, error) {
	if lot.Status == LotClosed {
		return 0, ValidationError(fmt.Sprintf("lot %d is already closed", lot.ID))
	}
	factor := lotFactor(splits, lot, date)
	if available := lot.Quantity * factor; sel.Quantity > available+tolerance {
		return 0, ValidationError(fmt.Sprintf(
			"lot %d has only %.4f shares available, requested %.4f",
			lot.ID, available, sel.Quantity))
	}
	return factor, nil
}

// allocateLotsManual allocates sell quantity against explicitly specified lots. The quantities are in the shares of the
// sell date, splits are the active splits of the instrument. A selection can have up to tolerance more shares than its
// lot. Returns the total cost basis.
func allocateLotsManual(ctx context.Context, tx *gorm.DB, splits []Split,
	selections []LotSelection, tolerance float64, proceeds float64, sellQty float64,
	sellDate time.Time, sellTradeID uint,
) (float64, error) {
	var totalCostBasis float64

	for _, sel := range selections {
		if sel.Quantity <= 0 {
			continue
		}

		lot, err := loadLot(ctx, tx, sel.LotID)
		if err != nil {
			return 0, err
		}
		factor, err := checkSelection(splits, lot, sel, tolerance, sellDate)
		if err != nil {
			return 0, err
		}

		allocProceeds := roundMoney(proceeds * (sel.Quantity / sellQty))
		allocCost, err := sellFromLot(ctx, tx, &lot, lotUnits(sel.Quantity, factor, lot), sel.Quantity, allocProceeds, sellDate, sellTradeID)
		if err != nil {
			return 0, err
		}

		totalCostBasis += allocCost
	}

	return totalCostBasis, nil
}

// transferLots closes source lots and creates new lots in the target account with the same cost basis. Without lot
// selections, it takes the oldest lots. The selections must have enough shares for the quantity.
//
// qty and the selections are in the shares of the transfer date. A new lot keeps the open date and the cost of its
// source lot, so it has the same lot units. splits are the active splits of the instrument.
func transferLots(ctx context.Context, tx *gorm.DB, splits []Split, sourceAccountID, targetAccountID, instrumentID uint, qty float64, selections []LotSelection, date time.Time, tradeID uint) error {
	lots, factors, available, err := openLots(ctx, tx, splits, sourceAccountID, instrumentID, date)
	if err != nil {
		return err
	}
	tolerance := dustTolerance(splits, qty)
	if available < qty-tolerance {
		return ValidationError("insufficient quantity for transfer")
	}

	if len(selections) == 0 {
		for i, lot := range lots {
			selections = append(selections, LotSelection{LotID: lot.ID, Quantity: lot.Quantity * factors[i]})
		}
	}
	remaining := qty // in the shares of the transfer date
	for _, sel := range selections {
		if remaining <= tolerance {
			break
		}

		i := slices.IndexFunc(lots, func(lot dbLot) bool { return lot.ID == sel.LotID })
		if i < 0 {
			return ValidationError(fmt.Sprintf("lot %d is not an open lot of the source account", sel.LotID))
		}
		lot := &lots[i]
		moveQty := takeUpTo(min(lot.Quantity*factors[i], sel.Quantity), remaining, tolerance)
		lotQty := lotUnits(moveQty, factors[i], *lot)
		if err := takeFromLot(ctx, tx, lot, lotQty, date); err != nil {
			return err
		}

		// Create new lot in target account with same cost basis
		newLot := dbLot{
			TradeID:      tradeID,
			AccountID:    targetAccountID,
			InstrumentID: instrumentID,
			OpenDate:     lot.OpenDate, // preserve original open date for FIFO ordering
			Quantity:     lotQty,
			OriginalQty:  lotQty,
			CostPerShare: lot.CostPerShare,
			CostBasis:    roundMoney(lotQty * lot.CostPerShare),
			Status:       LotOpen,
			EntryQty:     moveQty,
			EntryDate:    date,
			SourceLotID:  lot.ID,
		}
		if err := tx.WithContext(ctx).Create(&newLot).Error; err != nil {
			return fmt.Errorf("failed to create target lot: %w", err)
		}

		remaining -= moveQty
	}

	return nil
}

// vestLots moves shares from source lots to a target account, overriding cost basis
// with the vesting price. Unlike transferLots which preserves cost basis, this function
// sets the new lot's CostPerShare to vestingPrice and OpenDate to vestDate.
// A selection can have up to tolerance more shares than its lot. splits are the active splits of the instrument.
func vestLots(ctx context.Context, tx *gorm.DB, splits []Split,
	selections []LotSelection, tolerance float64, vestingPrice float64, vestDate time.Time,
	tradeID, sourceAccountID, targetAccountID, instrumentID uint,
) error {
	for _, sel := range selections {
		if sel.Quantity <= 0 {
			continue
		}

		lot, factor, err := loadSelectedLot(ctx, tx, splits, sel, tolerance, vestDate, sourceAccountID, instrumentID, "vest")
		if err != nil {
			return err
		}
		if err := consumeLot(ctx, tx, lot, lotUnits(sel.Quantity, factor, lot), sel.Quantity, vestDate, tradeID, "vest"); err != nil {
			return err
		}

		// Create new lot in target with vesting price as cost basis. It opens on the vest date, so its lot units are the
		// shares of the selection.
		newLot := dbLot{
			TradeID:      tradeID,
			AccountID:    targetAccountID,
			InstrumentID: instrumentID,
			OpenDate:     vestDate,
			Quantity:     sel.Quantity,
			OriginalQty:  sel.Quantity,
			CostPerShare: vestingPrice,
			CostBasis:    roundMoney(sel.Quantity * vestingPrice),
			Status:       LotOpen,
			EntryQty:     sel.Quantity,
			EntryDate:    vestDate,
		}
		if err := tx.WithContext(ctx).Create(&newLot).Error; err != nil {
			return fmt.Errorf("failed to create vested lot: %w", err)
		}
	}

	return nil
}

// loadSelectedLot returns the lot of a selection, for an operation ("vest" or "forfeit") on date on the shares of one
// account and instrument, and the split factor from the open date of the lot to date. The quantity of the selection is
// in the shares of date. It returns a ValidationError if the lot belongs to another account or instrument, is closed, or
// has fewer shares than the selection minus tolerance. splits are the active splits of the instrument.
func loadSelectedLot(ctx context.Context, tx *gorm.DB, splits []Split, sel LotSelection, tolerance float64, date time.Time, accountID, instrumentID uint, operation string) (dbLot, float64, error) {
	lot, err := loadLot(ctx, tx, sel.LotID)
	if err != nil {
		return dbLot{}, 0, err
	}
	if lot.AccountID != accountID {
		return dbLot{}, 0, ValidationError(fmt.Sprintf("lot %d does not belong to the source account", sel.LotID))
	}
	if lot.InstrumentID != instrumentID {
		return dbLot{}, 0, ValidationError(fmt.Sprintf("lot %d instrument does not match the %s instrument", sel.LotID, operation))
	}
	factor, err := checkSelection(splits, lot, sel, tolerance, date)
	if err != nil {
		return dbLot{}, 0, err
	}
	return lot, factor, nil
}

// consumeLot takes shares out of a source lot, and closes the lot when none are left. It records the lot as a disposal of
// the trade, so that GetTransaction finds the selected lots and a delete can give the shares back. The trade is the
// transfer-in of a vest or the trade of a forfeit, although the field is named SellTradeID. quantity is in lot units, and
// entryQty in the shares of date.
func consumeLot(ctx context.Context, tx *gorm.DB, lot dbLot, quantity, entryQty float64, date time.Time, tradeID uint, operation string) error {
	if err := takeFromLot(ctx, tx, &lot, quantity, date); err != nil {
		return err
	}

	disposal := dbLotDisposal{
		LotID:       lot.ID,
		SellTradeID: tradeID,
		Quantity:    quantity,
		EntryQty:    entryQty,
		Date:        date,
	}
	if err := tx.WithContext(ctx).Create(&disposal).Error; err != nil {
		return fmt.Errorf("failed to create %s disposal: %w", operation, err)
	}
	return nil
}

// forfeitLots closes/reduces source lots for a stock forfeit. Unlike vestLots,
// no new lots are created (the shares simply disappear). dbLotDisposal records
// are created so that the operation can be reversed on delete.
// A selection can have up to tolerance more shares than its lot. splits are the active splits of the instrument.
func forfeitLots(ctx context.Context, tx *gorm.DB, splits []Split,
	selections []LotSelection, tolerance float64, forfeitDate time.Time,
	tradeID, sourceAccountID, instrumentID uint,
) error {
	for _, sel := range selections {
		if sel.Quantity <= 0 {
			continue
		}
		lot, factor, err := loadSelectedLot(ctx, tx, splits, sel, tolerance, forfeitDate, sourceAccountID, instrumentID, "forfeit")
		if err != nil {
			return err
		}
		if err := consumeLot(ctx, tx, lot, lotUnits(sel.Quantity, factor, lot), sel.Quantity, forfeitDate, tradeID, "forfeit"); err != nil {
			return err
		}
	}
	return nil
}

type ListLotsOpts struct {
	AccountID    uint
	InstrumentID uint
	Status       *LotStatus
	BeforeDate   *time.Time
	// AsOf, when set, gives the lots in the shares of that date: Quantity, OriginalQty and ShortQty are multiplied by the
	// split factor from the open date of each lot to AsOf, and CostPerShare is divided by it. Without it, the lots are in
	// lot units, as stored.
	AsOf *time.Time
}

func (store *Store) ListLots(ctx context.Context, opts ListLotsOpts) ([]Lot, error) {
	db := store.db.WithContext(ctx).Table("db_lots")

	if opts.AccountID != 0 {
		db = db.Where("account_id = ?", opts.AccountID)
	}
	if opts.InstrumentID != 0 {
		db = db.Where("instrument_id = ?", opts.InstrumentID)
	}
	if opts.Status != nil {
		db = db.Where("status = ?", *opts.Status)
	}
	if opts.BeforeDate != nil {
		db = db.Where("open_date <= ?", *opts.BeforeDate)
	}

	db = db.Order("open_date ASC, id ASC")

	var lots []dbLot
	if err := db.Find(&lots).Error; err != nil {
		return nil, err
	}

	result := make([]Lot, len(lots))
	for i, l := range lots {
		result[i] = lotFromDb(l)
	}
	if opts.AsOf == nil {
		return result, nil
	}
	return store.lotsAsOf(ctx, result, *opts.AsOf)
}

// lotsAsOf converts lots from lot units into the shares of date. The cost basis does not change.
func (store *Store) lotsAsOf(ctx context.Context, lots []Lot, date time.Time) ([]Lot, error) {
	instrumentIDs := make([]uint, len(lots))
	for i, l := range lots {
		instrumentIDs[i] = l.InstrumentID
	}
	splits, err := store.loadSplits(ctx, instrumentIDs...)
	if err != nil {
		return nil, err
	}
	for i := range lots {
		l := &lots[i]
		factor := splitFactorBetween(splits[l.InstrumentID], l.OpenDate, date)
		if factor == 1 {
			continue
		}
		l.Quantity *= factor
		l.OriginalQty *= factor
		l.ShortQty *= factor
		l.CostPerShare /= factor
	}
	return lots, nil
}

// ---------------------------------------------------------------------------
// Positions
// ---------------------------------------------------------------------------

type dbPosition struct {
	ID           uint    `gorm:"primaryKey"`
	AccountID    uint    `gorm:"not null;uniqueIndex:idx_acct_inst"`
	InstrumentID uint    `gorm:"not null;uniqueIndex:idx_acct_inst"`
	Quantity     float64 `gorm:"not null;default:0"`
	CostBasis    float64 `gorm:"not null;default:0"`
	AvgCost      float64 `gorm:"not null;default:0"`
	UpdatedAt    time.Time
	// ShortAfterSplit is true when a lot of the position has a ShortQty: a split change left a disposal or transfer
	// with more shares than its lot had.
	ShortAfterSplit bool `gorm:"not null;default:false"`
}

// Position holds the shares of an instrument in an account, in today's shares: the splits after the open date of each
// lot are applied. CostBasis is the cost of those shares, and AvgCost the cost per share of today.
type Position struct {
	ID              uint
	AccountID       uint
	InstrumentID    uint
	Quantity        float64
	CostBasis       float64
	AvgCost         float64
	ShortAfterSplit bool // a lot of the position has more shares taken from it than it had, see dbLot.ShortQty
}

func positionFromDb(p dbPosition) Position {
	return Position{
		ID:              p.ID,
		AccountID:       p.AccountID,
		InstrumentID:    p.InstrumentID,
		Quantity:        p.Quantity,
		CostBasis:       p.CostBasis,
		AvgCost:         p.AvgCost,
		ShortAfterSplit: p.ShortAfterSplit,
	}
}

// updatePosition recalculates a position from its open lots and upserts db_positions. The quantity is in today's
// shares: each lot counts lot.Quantity times the split factor from its open date to now. A split date is never in the
// future, so the quantity only changes when the lots or the splits change. splits are the active splits of the
// instrument, loaded before the write transaction.
func (store *Store) updatePosition(ctx context.Context, tx *gorm.DB, splits []Split, accountID, instrumentID uint) error {
	var lots []dbLot
	if err := tx.WithContext(ctx).
		Where("account_id = ? AND instrument_id = ?", accountID, instrumentID).
		Order("id ASC").
		Find(&lots).Error; err != nil {
		return err
	}

	now := time.Now()
	pos := dbPosition{AccountID: accountID, InstrumentID: instrumentID}
	totalCost := 0.0
	for _, lot := range lots {
		if lot.ShortQty > LotQtyEpsilon {
			pos.ShortAfterSplit = true
		}
		if lot.Status != LotOpen && lot.Status != LotPartial {
			continue
		}
		pos.Quantity += lot.Quantity * lotFactor(splits, lot, now)
		totalCost += lot.CostBasis
	}
	pos.CostBasis = roundMoney(totalCost)
	if pos.Quantity > 0 {
		pos.AvgCost = roundMoney(totalCost / pos.Quantity)
	}

	return tx.WithContext(ctx).
		Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "account_id"}, {Name: "instrument_id"}},
			DoUpdates: clause.AssignmentColumns([]string{"quantity", "cost_basis", "avg_cost", "short_after_split", "updated_at"}),
		}).
		Create(&pos).Error
}

func (store *Store) GetPosition(ctx context.Context, accountID, instrumentID uint) (Position, error) {
	var pos dbPosition
	if err := store.db.WithContext(ctx).
		Where("account_id = ? AND instrument_id = ?", accountID, instrumentID).
		First(&pos).Error; err != nil {
		return Position{}, err
	}
	return positionFromDb(pos), nil
}

type ListPositionsOpts struct {
	AccountID uint
}

func (store *Store) ListPositions(ctx context.Context, opts ListPositionsOpts) ([]Position, error) {
	db := store.db.WithContext(ctx).Model(&dbPosition{})

	if opts.AccountID != 0 {
		db = db.Where("account_id = ?", opts.AccountID)
	}

	// Only return positions with non-zero quantity, and those with the short after split warning, so that it shows
	db = db.Where("(quantity > 0 OR short_after_split = ?)", true)

	var positions []dbPosition
	if err := db.Find(&positions).Error; err != nil {
		return nil, err
	}

	result := make([]Position, len(positions))
	for i, p := range positions {
		result[i] = positionFromDb(p)
	}
	return result, nil
}

func (store *Store) ListAllPositions(ctx context.Context) ([]Position, error) {
	return store.ListPositions(ctx, ListPositionsOpts{})
}

// ---------------------------------------------------------------------------
// Instrument Returns (aggregated per instrument across all accounts)
// ---------------------------------------------------------------------------

type InstrumentReturn struct {
	InstrumentID     uint
	TotalInvested    float64 // sum of cost basis from buy/grant trades
	RealizedProceeds float64 // sum of proceeds from sell disposals
	RealizedGL       float64 // sum of realized gain/loss from sell disposals
	CurrentQuantity  float64 // quantity still held (open positions)
	CurrentCostBasis float64 // cost basis of remaining open position
	FirstTradeDate   time.Time
	LastTradeDate    time.Time
}

func (store *Store) ListInstrumentReturns(ctx context.Context) ([]InstrumentReturn, error) {
	// Step 1: invested amounts from buy/grant trades per instrument
	type investedRow struct {
		InstrumentID  uint    `gorm:"column:instrument_id"`
		TotalInvested float64 `gorm:"column:total_invested"`
	}
	var invested []investedRow
	if err := store.db.WithContext(ctx).
		Table("db_trades").
		Select("instrument_id, SUM(total_amount) as total_invested").
		Where("trade_type IN ?", []TradeType{BuyTrade, GrantTrade}).
		Group("instrument_id").
		Find(&invested).Error; err != nil {
		return nil, fmt.Errorf("failed to query invested amounts: %w", err)
	}

	// Step 2: realized returns from sell disposals per instrument
	type realizedRow struct {
		InstrumentID    uint    `gorm:"column:instrument_id"`
		TotalProceeds   float64 `gorm:"column:total_proceeds"`
		TotalRealizedGL float64 `gorm:"column:total_realized_gl"`
	}
	var realized []realizedRow
	if err := store.db.WithContext(ctx).
		Table("db_lot_disposals d").
		Joins("JOIN db_lots l ON d.lot_id = l.id").
		Joins("JOIN db_trades t ON d.sell_trade_id = t.id").
		Select("l.instrument_id, SUM(d.proceeds) as total_proceeds, SUM(d.realized_gl) as total_realized_gl").
		Where("t.trade_type = ?", SellTrade).
		Group("l.instrument_id").
		Find(&realized).Error; err != nil {
		return nil, fmt.Errorf("failed to query realized returns: %w", err)
	}

	// Step 3: current open positions per instrument (across all accounts)
	type positionRow struct {
		InstrumentID uint    `gorm:"column:instrument_id"`
		TotalQty     float64 `gorm:"column:total_qty"`
		TotalCost    float64 `gorm:"column:total_cost"`
	}
	var positions []positionRow
	if err := store.db.WithContext(ctx).
		Table("db_positions").
		Select("instrument_id, SUM(quantity) as total_qty, SUM(cost_basis) as total_cost").
		Where("quantity > 0").
		Group("instrument_id").
		Find(&positions).Error; err != nil {
		return nil, fmt.Errorf("failed to query current positions: %w", err)
	}

	// Step 4: first and last trade date per instrument
	tradeDates, err := store.tradeDateRanges(ctx)
	if err != nil {
		return nil, err
	}

	// Combine by instrument
	byInst := map[uint]*InstrumentReturn{}
	instrument := func(id uint) *InstrumentReturn {
		r, ok := byInst[id]
		if !ok {
			dates := tradeDates[id]
			r = &InstrumentReturn{InstrumentID: id, FirstTradeDate: dates.first, LastTradeDate: dates.last}
			byInst[id] = r
		}
		return r
	}
	for _, inv := range invested {
		instrument(inv.InstrumentID).TotalInvested = inv.TotalInvested
	}
	for _, real := range realized {
		r := instrument(real.InstrumentID)
		r.RealizedProceeds = real.TotalProceeds
		r.RealizedGL = real.TotalRealizedGL
	}
	for _, pos := range positions {
		r := instrument(pos.InstrumentID)
		r.CurrentQuantity = pos.TotalQty
		r.CurrentCostBasis = pos.TotalCost
	}

	result := make([]InstrumentReturn, 0, len(byInst))
	for _, r := range byInst {
		result = append(result, *r)
	}
	return result, nil
}

// dateRange holds the first and the last date of the trades of an instrument.
type dateRange struct {
	first time.Time
	last  time.Time
}

// tradeDateRanges returns the date range of the trades of every instrument. It reads the dates through the GORM model,
// because SQLite returns the result of an aggregate function on a date as a string.
func (store *Store) tradeDateRanges(ctx context.Context) (map[uint]dateRange, error) {
	var trades []dbTrade
	if err := store.db.WithContext(ctx).
		Order("date ASC").
		Find(&trades).Error; err != nil {
		return nil, fmt.Errorf("failed to query trades for date ranges: %w", err)
	}
	ranges := map[uint]dateRange{}
	for _, t := range trades {
		r, ok := ranges[t.InstrumentID]
		if !ok || t.Date.Before(r.first) {
			r.first = t.Date
		}
		if !ok || t.Date.After(r.last) {
			r.last = t.Date
		}
		ranges[t.InstrumentID] = r
	}
	return ranges, nil
}
