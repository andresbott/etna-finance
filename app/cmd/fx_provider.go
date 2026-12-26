package cmd

import (
	"fmt"

	"github.com/andresbott/etna/internal/marketdata/importer"
)

// newFXClient returns the client of the configured source of exchange rates. The client is nil for massive without API
// keys: Etna starts, and the FX tasks fail with a message that says what to set.
func newFXClient(c MarketDataImportersCfg) (importer.FXClient, error) {
	var client importer.FXClient
	switch c.FXProvider {
	case FXProviderFrankfurter:
		client = importer.NewFrankfurterClient(importer.FrankfurterCfg{
			BaseURL:   c.Frankfurter.BaseURL,
			Providers: c.Frankfurter.Providers,
		})
	case FXProviderMassive:
		if len(c.Massive.APIKeys) == 0 {
			break
		}
		pool, err := importer.NewMassiveFXPool(c.Massive.APIKeys)
		if err != nil {
			return nil, err // not the pool: a nil *FXPool in the interface is not nil
		}
		client = pool
	default:
		return nil, fmt.Errorf("unknown FX provider %q", c.FXProvider)
	}
	return client, nil
}
