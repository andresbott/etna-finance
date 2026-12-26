package cmd

import (
	"fmt"
	"testing"
)

func TestNewFXClient(t *testing.T) {
	keys := MarketDataImporterConfig{APIKeys: []string{"one", "two"}}
	for _, tc := range []struct {
		name    string
		cfg     MarketDataImportersCfg
		want    string // the type of the client
		wantErr bool
	}{
		{name: "frankfurter", cfg: MarketDataImportersCfg{FXProvider: "frankfurter", Massive: keys}, want: "*importer.FrankfurterClient"},
		{name: "massive with keys", cfg: MarketDataImportersCfg{FXProvider: "massive", Massive: keys}, want: "*importer.FXPool"},
		// The tasks compare the client with nil, so a nil pointer in the interface would crash them.
		{name: "massive without keys", cfg: MarketDataImportersCfg{FXProvider: "massive"}, want: "<nil>"},
		{
			name: "massive with an empty key", cfg: MarketDataImportersCfg{FXProvider: "massive", Massive: MarketDataImporterConfig{APIKeys: []string{""}}},
			want: "<nil>", wantErr: true,
		},
		{name: "unknown", cfg: MarketDataImportersCfg{FXProvider: "yahoo", Massive: keys}, want: "<nil>", wantErr: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client, err := newFXClient(tc.cfg)
			if (err != nil) != tc.wantErr {
				t.Fatalf("got error %v, want an error: %v", err, tc.wantErr)
			}
			if got := fmt.Sprintf("%T", client); got != tc.want {
				t.Errorf("client is %s, want %s", got, tc.want)
			}
		})
	}
}
