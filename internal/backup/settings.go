package backup

import (
	"context"

	"github.com/andresbott/etna/internal/appsettings"
)

const settingsFile = "settings.json"

// settingsV1 holds the choices of the user. Without a settings store, the file contains null.
type settingsV1 struct {
	DateFormat            string `json:"dateFormat"`
	InvestmentInstruments bool   `json:"investmentInstruments"`
	Rsu                   bool   `json:"rsu"`
	FinancialSimulator    bool   `json:"financialSimulator"`
	TaxSimulator          bool   `json:"taxSimulator"`
	PaperTrading          bool   `json:"paperTrading"`
	PensionSimulator      bool   `json:"pensionSimulator"`
	MortgageSimulator     bool   `json:"mortgageSimulator"`
}

func writeSettings(ctx context.Context, zw *zipWriter, store *appsettings.Store) error {
	if store == nil {
		return zw.writeJSONFile(settingsFile, nil)
	}
	settings, err := store.Export(ctx)
	if err != nil {
		return err
	}
	return zw.writeJSONFile(settingsFile, settingsV1(settings))
}

func checkSettings(settings *settingsV1) error {
	if settings == nil {
		return nil
	}
	return appsettings.ValidateDateFormat(settings.DateFormat)
}

// importSettings keeps the current settings if the backup has none.
func importSettings(ctx context.Context, store *appsettings.Store, settings *settingsV1) error {
	if store == nil || settings == nil {
		return nil
	}
	return store.Restore(ctx, appsettings.Settings(*settings))
}
