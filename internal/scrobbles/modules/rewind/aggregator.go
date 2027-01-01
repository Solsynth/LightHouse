package rewind

import (
	"context"
	"encoding/json"
	"log/slog"
	"sync"
	"time"

	"github.com/google/uuid"
	ggen "src.solsynth.dev/sosys/lighthouse/shared/proto"

	"src.solsynth.dev/sosys/lighthouse/internal/scrobbles/model"
)

// eventTimeout bounds one downstream GetRewindEvent call. A stalled service
// costs its own key in the document, not the whole generation.
const eventTimeout = 5 * time.Second

// generate builds (or refreshes) the account's rewind document for one year:
// Pulsar's own media stats plus one payload per fleet service that answers
// DyRewindService. A downstream failure omits that service's key instead of
// failing the whole entry, so a rewind still generates with a sibling down.
func (i *instance) generate(ctx context.Context, accountID uuid.UUID, year int) (*model.RewindEntry, error) {
	document := map[string]json.RawMessage{}

	// Pulsar's own payload, computed locally.
	start, end := yearWindow(year)
	if stats, err := i.core.Store.GetMediaStats(ctx, accountID, "", &start, &end); err != nil {
		i.log().Warn("rewind: local media stats failed", "account_id", accountID, "year", year, "error", err)
	} else if raw, err := json.Marshal(stats); err == nil {
		document[ServiceID] = raw
	} else {
		i.log().Warn("rewind: local media stats encode failed", "error", err)
	}

	// Every configured (or discovered) sibling that answers DyRewindService.
	// A standalone build without fleet clients has no downstream keys. The
	// calls run together so one slow or offline sibling costs only its own
	// eventTimeout instead of serialising every service behind it.
	if i.core.Clients != nil && len(i.core.Clients.Rewind) > 0 {
		type result struct {
			name    string
			payload json.RawMessage
		}
		results := make(chan result, len(i.core.Clients.Rewind))
		var wg sync.WaitGroup
		for name, client := range i.core.Clients.Rewind {
			wg.Add(1)
			go func(name string, client ggen.DyRewindServiceClient) {
				defer wg.Done()
				payload, err := fetchEvent(ctx, client, accountID, year)
				if err != nil {
					i.log().Warn("rewind: downstream service failed; omitted from document",
						"service", name, "account_id", accountID, "year", year, "error", err)
					return
				}
				if payload != nil {
					results <- result{name: name, payload: payload}
				}
			}(name, client)
		}
		wg.Wait()
		close(results)
		for item := range results {
			document[item.name] = item.payload
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	// Persona writes a blurb per section and one overall summary. The raw
	// payloads are already gathered; summaries are additive and fail soft.
	if summary := i.summarize(ctx, accountID, year, document); summary != nil {
		if raw, err := json.Marshal(summary); err == nil {
			document[model.RewindSummariesKey] = raw
		} else {
			i.log().Warn("rewind: summary encode failed", "year", year, "error", err)
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return i.save(ctx, accountID, year, document)
}

func (i *instance) save(ctx context.Context, accountID uuid.UUID, year int, document map[string]json.RawMessage) (*model.RewindEntry, error) {
	raw, err := json.Marshal(document)
	if err != nil {
		return nil, err
	}

	entry := &model.RewindEntry{
		ID:            uuid.New(),
		Year:          year,
		SchemaVersion: model.RewindSchemaVersion,
		Visibility:    model.RewindVisibilityPrivate,
		Data:          raw,
		AccountID:     accountID,
	}
	stored, err := i.core.Store.UpsertRewindEntry(ctx, entry)
	if err != nil {
		return nil, err
	}
	return stored, nil
}

// fetchEvent calls one service and returns its JSON payload. A service that
// has nothing to say answers empty data bytes and maps to nil (its key is
// omitted rather than an empty object).
func fetchEvent(ctx context.Context, client ggen.DyRewindServiceClient, accountID uuid.UUID, year int) (json.RawMessage, error) {
	callCtx, cancel := context.WithTimeout(ctx, eventTimeout)
	defer cancel()
	event, err := client.GetRewindEvent(callCtx, &ggen.DyRequestRewindEvent{
		AccountId: accountID.String(),
		Year:      int32(year),
	})
	if err != nil {
		return nil, err
	}
	if event == nil || len(event.GetData()) == 0 {
		return nil, nil
	}
	// Normalize an empty JSON object to nil so the key stays out of the
	// document; the provider had nothing to say for this account.
	if string(event.GetData()) == "{}" {
		return nil, nil
	}
	return json.RawMessage(event.GetData()), nil
}

func (i *instance) log() *slog.Logger {
	if i.core != nil && i.core.Log != nil {
		return i.core.Log
	}
	return slog.Default()
}
