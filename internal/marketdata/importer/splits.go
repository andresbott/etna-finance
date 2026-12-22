package importer

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/massive-com/client-go/v2/rest/models"
)

// SplitPoint is one stock split found by the provider: From old shares become To new shares on Date.
type SplitPoint struct {
	Date     time.Time
	From, To float64
}

// SplitsClient fetches the stock splits of a symbol. Implementations may wrap a single API key or a pool of clients
// for key rotation. The client only yields data; the caller persists it.
type SplitsClient interface {
	FetchSplits(ctx context.Context, symbol string) ([]SplitPoint, error)
}

// FetchSplits implements SplitsClient by listing all splits of the ticker over all pages. Splits with an execution
// date after today are dropped, because the shares of a future split are not in force yet.
func (c *MassiveClient) FetchSplits(ctx context.Context, symbol string) ([]SplitPoint, error) {
	if symbol == "" {
		return nil, errors.New("symbol is required")
	}
	params := models.ListSplitsParams{}.WithTicker(models.EQ, symbol)
	iter := c.rest.ListSplits(ctx, params)
	today := time.Now().UTC().Truncate(24 * time.Hour)
	var points []SplitPoint
	for iter.Next() {
		item := iter.Item()
		date := time.Time(item.ExecutionDate).UTC()
		if date.IsZero() || date.After(today) {
			continue
		}
		points = append(points, SplitPoint{Date: date, From: item.SplitFrom, To: item.SplitTo})
	}
	if err := iter.Err(); err != nil {
		return nil, fmt.Errorf("list splits for %s: %w", symbol, err)
	}
	return points, nil
}

// SplitsPool is a SplitsClient that rotates over multiple clients (e.g. MassiveClients with different API keys). It
// advances after every call; on error it retries with the next client until one succeeds or all have failed.
type SplitsPool struct {
	clients []SplitsClient
	mu      sync.Mutex
	current int
}

// NewSplitsPool returns a SplitsClient that rotates over the given clients. At least one client is required.
func NewSplitsPool(clients ...SplitsClient) (*SplitsPool, error) {
	if len(clients) == 0 {
		return nil, errors.New("at least one splits client is required")
	}
	for _, c := range clients {
		if c == nil {
			return nil, errors.New("splits client cannot be nil")
		}
	}
	return &SplitsPool{clients: clients}, nil
}

// NewMassiveSplitsPool builds a SplitsPool of MassiveClients from the given API keys.
func NewMassiveSplitsPool(apiKeys []string) (*SplitsPool, error) {
	if len(apiKeys) == 0 {
		return nil, errors.New("at least one API key is required")
	}
	clients := make([]SplitsClient, len(apiKeys))
	for i, key := range apiKeys {
		if key == "" {
			return nil, fmt.Errorf("API key at index %d is empty", i)
		}
		clients[i] = NewMassiveClient(key)
	}
	return NewSplitsPool(clients...)
}

// FetchSplits implements SplitsClient.
func (p *SplitsPool) FetchSplits(ctx context.Context, symbol string) ([]SplitPoint, error) {
	p.mu.Lock()
	n := len(p.clients)
	startAt := p.current
	p.mu.Unlock()

	var lastErr error
	for i := range n {
		idx := (startAt + i) % n
		points, err := p.clients[idx].FetchSplits(ctx, symbol)
		p.mu.Lock()
		p.current = (idx + 1) % n
		p.mu.Unlock()
		if err == nil {
			return points, nil
		}
		lastErr = err
	}
	return nil, lastErr
}
