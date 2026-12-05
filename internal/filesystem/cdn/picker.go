package cdn

import (
	"hash/fnv"
	"math"
	"net/url"
	"strings"
)

// pick selects a relay with weighted rendezvous hashing. The same file and
// variant always score the same way, so one edge caches one object; weights
// shift traffic without reshuffling every file onto a new edge.
func pick(relays []relay, fileID string, params url.Values) relay {
	query := params.Encode()
	best := relays[0]
	bestScore := math.Inf(-1)

	for _, candidate := range relays {
		hash := fnv.New64a()
		_, _ = hash.Write([]byte(candidate.ID))
		_, _ = hash.Write([]byte{0})
		_, _ = hash.Write([]byte(fileID))
		_, _ = hash.Write([]byte("?"))
		_, _ = hash.Write([]byte(query))

		fraction := float64(hash.Sum64()) / float64(math.MaxUint64)
		if fraction <= 0 {
			fraction = math.SmallestNonzeroFloat64
		}
		weight := candidate.Weight
		if weight < 1 {
			weight = 1
		}
		score := float64(weight) / -math.Log(fraction)
		if score > bestScore {
			best = candidate
			bestScore = score
		}
	}
	return best
}

// normalizeBaseURL is shared by the catalog loader and tests.
func normalizeBaseURL(raw string) (string, bool) {
	trimmed := strings.TrimRight(strings.TrimSpace(raw), "/")
	parsed, err := url.Parse(trimmed)
	if err != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		return "", false
	}
	if parsed.RawQuery != "" || parsed.Fragment != "" {
		return "", false
	}
	return trimmed, true
}
