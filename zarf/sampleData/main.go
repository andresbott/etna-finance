// Command sampleData fills a running etna with sample data.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
)

// Environment variable key.
const envAPIBase = "API_BASE_URL"

// Global HTTP client.
var client = &http.Client{}

// main fills a running server with sample data. It sends no user name, so the server must
// use the auth method "none".
func main() {
	apiBase := os.Getenv(envAPIBase)
	if apiBase == "" {
		apiBase = "http://localhost:8085"
	}

	// ======================================================================
	// Create account provider
	// ======================================================================

	for i, provider := range Accounts {
		providerID, err := createProvider(apiBase, provider)
		if err != nil {
			slog.Error(fmt.Sprintf("Failed to create provider: %v", err))
		}
		slog.Info("✅ Provider created", "name", provider.Name, "id", providerID)
		Accounts[i].ID = providerID

		for j, acc := range provider.Accounts {
			acc.ProviderID = providerID
			accountID, err := createAccount(apiBase, acc)
			if err != nil {
				slog.Error(fmt.Sprintf("Failed to create account: %v", err))
			}
			Accounts[i].Accounts[j].ID = accountID
			slog.Info(fmt.Sprintf("✅ Account '%s' created successfully\n", acc.Name))
		}
	}

	// ======================================================================
	// Create categories
	// ======================================================================

	// Create expense categories from nested structure
	expenseCategoryIDs, err := createCategoriesRecursive(apiBase, "expense", ExpenseCategories, 0)
	if err != nil {
		slog.Error(fmt.Sprintf("Failed to create expense categories: %v", err))
	}

	// Create income categories from nested structure
	incomeCategoryIDs, err := createCategoriesRecursive(apiBase, "income", IncomeCategories, 0)
	if err != nil {
		slog.Error(fmt.Sprintf("Failed to create income categories: %v", err))
	}

	// ======================================================================
	// Create instruments
	// ======================================================================

	for i := range Instruments {
		instID, err := createInstrument(apiBase, Instruments[i])
		if err != nil {
			slog.Error("Failed to create instrument", "symbol", Instruments[i].Symbol, "error", err)
			continue
		}
		Instruments[i].ID = instID
		slog.Info("✅ Instrument created", "symbol", Instruments[i].Symbol, "id", instID)
	}

	// ======================================================================
	// Create sample entries
	// ======================================================================

	// Create entries from the Entries package variable
	for _, entryDef := range Entries {
		entry, err := convertEntryDefinitionToEntry(entryDef, expenseCategoryIDs, incomeCategoryIDs)
		if err != nil {
			slog.Error(fmt.Sprintf("Failed to convert entry definition: %v", err))
			continue
		}

		entryID, err := createEntry(apiBase, entry)
		if err != nil {
			slog.Error(fmt.Sprintf("Failed to create entry '%s': %v", entry.Description, err))
		} else {
			slog.Info("✅ Entry created", "description", entry.Description, "id", entryID)
		}
	}

	// ======================================================================
	// Create stock / instrument entries
	// ======================================================================

	for _, stockDef := range StockEntries {
		payload, err := convertStockEntryDefinitionToPayload(stockDef)
		if err != nil {
			slog.Error("Failed to convert stock entry", "description", stockDef.Description, "error", err)
			continue
		}
		entryID, err := createStockEntry(apiBase, payload)
		if err != nil {
			slog.Error("Failed to create stock entry", "description", stockDef.Description, "error", err)
		} else {
			slog.Info("✅ Stock entry created", "description", stockDef.Description, "id", entryID)
		}
	}

	slog.Info("Sample data creation completed successfully")
}

// postJSON is a helper that performs JSON POST requests.
func postJSON(url string, payload, response any) error {
	body, _ := json.Marshal(payload)

	//nolint:gosec // G704: baseURL is an operator-supplied local server address in a dev-only seeding tool, not untrusted input
	req, err := http.NewRequestWithContext(context.Background(), http.MethodPost, url, bytes.NewBuffer(body))
	if err != nil {
		return err
	}

	req.Header.Set("Content-Type", "application/json")

	//nolint:gosec // G704: baseURL is an operator-supplied local server address in a dev-only seeding tool, not untrusted input
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer func() {
		e := resp.Body.Close()
		if e != nil {
			panic(e)
		}
	}()

	if resp.StatusCode >= 300 {
		data, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("POST %s failed: %s", url, data)
	}

	if response != nil {
		if err := json.NewDecoder(resp.Body).Decode(response); err != nil {
			return err
		}
	}

	return nil
}
