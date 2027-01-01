package rewind

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"google.golang.org/grpc/metadata"
	gen "src.solsynth.dev/sosys/lighthouse/shared/proto"
)

// summaryTimeout bounds one Persona completion. A model can take several
// seconds; a stalled one costs the summary, not the rewind entry.
const summaryTimeout = 30 * time.Second

// summaries is the reserved "summaries" block of a rewind document.
type summaries struct {
	Overall  string            `json:"overall,omitempty"`
	Sections map[string]string `json:"sections,omitempty"`
}

// summarize asks Persona (DyPersonalityService/Complete) for one summary per
// service section and one overall summary. Returns nil when summaries are
// unconfigured or nothing could be produced: the entry still stores the raw
// payloads.
func (i *instance) summarize(ctx context.Context, accountID uuid.UUID, year int, document map[string]json.RawMessage) *summaries {
	if i.summaryAgent == "" || i.core == nil || i.core.Clients == nil || i.core.Clients.Personality == nil {
		return nil
	}

	services := make([]string, 0, len(document))
	for name := range document {
		services = append(services, name)
	}
	sort.Strings(services)
	if len(services) == 0 {
		return nil
	}

	result := &summaries{Sections: map[string]string{}}
	var mu sync.Mutex
	var wg sync.WaitGroup
	for _, service := range services {
		wg.Add(1)
		go func(service string) {
			defer wg.Done()
			text, err := i.completeSummary(ctx, accountID, sectionPrompt(year, service, document[service]))
			if err != nil {
				i.log().Warn("rewind: section summary failed", "service", service, "year", year, "error", err)
				return
			}
			if text = strings.TrimSpace(text); text != "" {
				mu.Lock()
				result.Sections[service] = text
				mu.Unlock()
			}
		}(service)
	}
	wg.Wait()

	if len(result.Sections) > 0 {
		text, err := i.completeSummary(ctx, accountID, overallPrompt(year, services, document, result.Sections))
		if err != nil {
			i.log().Warn("rewind: overall summary failed", "year", year, "error", err)
		} else if text = strings.TrimSpace(text); text != "" {
			result.Overall = text
		}
	}
	if len(result.Sections) == 0 && result.Overall == "" {
		return nil
	}
	return result
}

func (i *instance) completeSummary(ctx context.Context, accountID uuid.UUID, message string) (string, error) {
	callCtx, cancel := context.WithTimeout(ctx, summaryTimeout)
	defer cancel()
	// Persona reads the caller service out of band so the shared proto stays
	// stable and the usage ledger can attribute the cost to Pulsar.
	callCtx = metadata.AppendToOutgoingContext(callCtx, "x-caller-service", "pulsar")

	request := &gen.DyCompletePersonalityRequest{
		AgentId:   i.summaryAgent,
		AccountId: accountID.String(),
		Message:   message,
	}
	if i.summaryModel != "" {
		modelName := i.summaryModel
		request.Model = &modelName
	}
	reply, err := i.core.Clients.Personality.Complete(callCtx, request)
	if err != nil {
		return "", err
	}
	return reply.GetContent(), nil
}

// sectionPrompt asks for one service's blurb. The payload is passed verbatim
// so the model works from the same numbers the entry stores.
func sectionPrompt(year int, service string, payload json.RawMessage) string {
	return fmt.Sprintf(
		"You are writing one narrative chapter of a user's yearly Rewind (%d) on the Solar network.\n"+
			"Chapter: %s\n"+
			"Data (JSON):\n%s\n\n"+
			"Write a vivid, warm, reflective story paragraph about what this chapter reveals about the user's year "+
			"(3-4 sentences). Weave specific highlights, names, habits, and rhythms from the data into natural prose "+
			"rather than just listing stats; use only facts present in the data and never invent numbers. "+
			"Plain text, no markdown, no greeting, no preamble.",
		year, service, compactJSON(payload))
}

// overallPrompt combines the sections into the year's opening prologue.
func overallPrompt(year int, services []string, document map[string]json.RawMessage, sections map[string]string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "You are writing the opening prologue of a user's yearly Rewind (%d) on the Solar network.\n\n", year)
	for _, service := range services {
		fmt.Fprintf(&b, "## %s\n", service)
		if summary := sections[service]; summary != "" {
			fmt.Fprintf(&b, "Summary: %s\n", summary)
		}
		fmt.Fprintf(&b, "Data (JSON): %s\n\n", compactJSON(document[service]))
	}
	b.WriteString("Write a warm, personal year-end letter tying these chapters into one cohesive story " +
		"(4-6 sentences). Capture the mood, pace, and defining moments of their year; use only facts present " +
		"in the data and never invent numbers. Plain text, no markdown, no greeting, no preamble.")
	return b.String()
}

// compactJSON trims the payload to a bounded size so one large section cannot
// blow the model's context.
func compactJSON(raw json.RawMessage) string {
	const limit = 4000
	text := strings.TrimSpace(string(raw))
	if len(text) <= limit {
		return text
	}
	cut := limit
	for cut > 0 && !utf8.RuneStart(text[cut]) {
		cut--
	}
	return text[:cut] + "…(truncated)"
}
