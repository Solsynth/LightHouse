package fediverse

import (
	"bytes"
	"context"
	"crypto"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/sha512"
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"src.solsynth.dev/sosys/lighthouse/internal/sphere/store"
)

const (
	maxClockSkew      = 5 * time.Minute
	maxSignatureAge   = 5 * time.Minute
	maxSignatureAhead = 5 * time.Minute
)

type signatureHeader struct {
	KeyID     string
	Algorithm string
	Signature []byte
	Headers   []string
	Created   string
	Expires   string
	Opaque    string
}

func parseSignatureHeader(raw string) (*signatureHeader, error) {
	parts := map[string]string{}
	for _, chunk := range splitOutsideQuotes(raw, ',') {
		pair := strings.SplitN(chunk, "=", 2)
		key := strings.ToLower(strings.TrimSpace(pair[0]))
		value := ""
		if len(pair) == 2 {
			value = strings.Trim(strings.TrimSpace(pair[1]), `"`)
		}
		if key != "" {
			parts[key] = value
		}
	}
	encoded := parts["signature"]
	if encoded == "" {
		return nil, errors.New("signature header is missing the signature field")
	}
	headersRaw := parts["headers"]
	if headersRaw == "" {
		return nil, errors.New("signature header is missing the headers field")
	}
	keyID := parts["keyid"]
	if keyID == "" {
		return nil, errors.New("signature header is missing the keyId field")
	}
	signature, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return nil, fmt.Errorf("signature is not valid base64: %w", err)
	}
	algorithm := parts["algorithm"]
	if algorithm == "" {
		algorithm = "rsa-sha256"
	}
	headers := []string{}
	for _, header := range strings.Fields(headersRaw) {
		headers = append(headers, strings.ToLower(header))
	}
	return &signatureHeader{
		KeyID:     keyID,
		Algorithm: algorithm,
		Signature: signature,
		Headers:   headers,
		Created:   parts["created"],
		Expires:   parts["expires"],
		Opaque:    parts["opaque"],
	}, nil
}

// verifyIncoming validates an inbox request (supporting both RFC 9421 HTTP
// Message Signatures and draft-cavage) and returns the actor URI the signature
// belongs to. When a sender includes both RFC 9421 and draft-cavage headers
// (as Mastodon 4.3+ does), a failed RFC 9421 attempt falls back to draft-cavage
// if a draft-cavage Signature header is present.
func (s *server) verifyIncoming(r *http.Request, body []byte) (bool, string, error) {
	if r.Header.Get("Signature-Input") != "" && r.Header.Get("Signature") != "" {
		valid, actorURI, err := s.verifyIncomingRFC9421(r, body)
		if valid && err == nil {
			return true, actorURI, nil
		}
		if hasCavageSignatureHeader(r.Header.Values("Signature")) {
			if cValid, cActor, cErr := s.verifyIncomingCavage(r, body); cValid && cErr == nil {
				return true, cActor, nil
			}
		}
		return false, "", err
	}
	return s.verifyIncomingCavage(r, body)
}

func hasCavageSignatureHeader(values []string) bool {
	for _, raw := range values {
		if _, err := parseSignatureHeader(raw); err == nil {
			return true
		}
	}
	return false
}

func (s *server) verifyIncomingCavage(r *http.Request, body []byte) (bool, string, error) {
	values := r.Header.Values("Signature")
	if len(values) == 0 {
		return false, "", errors.New("request is missing the Signature header")
	}
	var signature *signatureHeader
	var parseErr error
	for _, raw := range values {
		parsed, err := parseSignatureHeader(raw)
		if err == nil {
			signature = parsed
			break
		}
		parseErr = err
	}
	if signature == nil {
		return false, "", parseErr
	}
	actorURI := strings.Split(signature.KeyID, "#")[0]
	if actorURI == "" {
		return false, "", errors.New("signature keyId has no actor URI")
	}

	required := []string{"(request-target)", "host", "date"}
	if r.Method == http.MethodPost || r.Method == http.MethodPut {
		required = append(required, "digest")
	}
	present := make(map[string]bool, len(signature.Headers))
	for _, header := range signature.Headers {
		present[header] = true
	}
	for _, header := range required {
		if !present[header] {
			return false, "", fmt.Errorf("request is missing required signed header %q", header)
		}
	}

	if err := verifySignatureClock(r, signature); err != nil {
		return false, "", err
	}
	if len(body) > 0 {
		if err := verifyDigest(r.Header.Get("Digest"), body); err != nil {
			return false, "", err
		}
	}

	ctx := r.Context()
	if ctx == nil {
		ctx = context.Background()
	}
	publicKey, err := s.keys.resolvePublicKey(ctx, signature.KeyID, actorURI)
	if err != nil {
		return false, "", err
	}

	verifyWithKey := func(pemKey string) error {
		var lastErr error
		for _, host := range candidateHosts(r, s.domain) {
			base := signingStringForRequest(r, signature.Headers, host, signature.Created, signature.Expires)
			if err := verifySignatureWithAlgorithm(pemKey, signature.Algorithm, base, signature.Signature); err == nil {
				return nil
			} else {
				lastErr = err
			}
		}
		return lastErr
	}

	if err := verifyWithKey(publicKey); err != nil {
		// The remote actor may have rotated its key since we cached it.
		if refreshed, refreshErr := s.keys.refreshPublicKey(ctx, signature.KeyID, actorURI); refreshErr == nil && refreshed != "" && refreshed != publicKey {
			if retryErr := verifyWithKey(refreshed); retryErr == nil {
				return true, actorURI, nil
			}
		}
		return false, "", err
	}
	return true, actorURI, nil
}

// ---- RFC 9421 HTTP Message Signatures -------------------------------------

type rfc9421Input struct {
	Label      string
	Components []string
	RawParams  string // exact "(...);..." substring for "@signature-params"
	KeyID      string
	Algorithm  string
	Created    string
	Expires    string
}

func (s *server) verifyIncomingRFC9421(r *http.Request, body []byte) (bool, string, error) {
	inputs, err := parseSignatureInputs(r.Header.Values("Signature-Input"))
	if err != nil || len(inputs) == 0 {
		if err == nil {
			err = errors.New("Signature-Input header is empty")
		}
		return false, "", err
	}
	sigs, err := parseRFC9421Signatures(r.Header.Values("Signature"))
	if err != nil || len(sigs) == 0 {
		if err == nil {
			err = errors.New("Signature header has no valid RFC 9421 byte sequences")
		}
		return false, "", err
	}

	var lastErr error
	matchedAny := false
	for i := range inputs {
		rawSig, ok := sigs[inputs[i].Label]
		if !ok || inputs[i].KeyID == "" {
			continue
		}
		matchedAny = true
		actorURI, err := s.verifySingleRFC9421(r, body, &inputs[i], rawSig)
		if err == nil {
			return true, actorURI, nil
		}
		lastErr = err
	}
	if !matchedAny {
		return false, "", errors.New("no matching labeled RFC 9421 signature with keyid found")
	}
	return false, "", lastErr
}

func (s *server) verifySingleRFC9421(r *http.Request, body []byte, chosen *rfc9421Input, sigBytes []byte) (string, error) {
	actorURI := strings.Split(chosen.KeyID, "#")[0]
	if actorURI == "" {
		return "", errors.New("signature keyid has no actor URI")
	}

	covered := make(map[string]bool, len(chosen.Components))
	for _, comp := range chosen.Components {
		covered[comp] = true
	}
	if !covered["@method"] && !covered["@request-target"] {
		return "", errors.New("RFC 9421 signature must cover @method or @request-target")
	}
	if !covered["@authority"] && !covered["@target-uri"] && !covered["host"] {
		return "", errors.New("RFC 9421 signature must cover @authority, @target-uri, or host")
	}

	clockCheck := &signatureHeader{Created: chosen.Created, Expires: chosen.Expires}
	if err := verifySignatureClock(r, clockCheck); err != nil {
		return "", err
	}
	if len(body) > 0 {
		switch {
		case covered["content-digest"]:
			if err := verifyContentDigest(r.Header.Get("Content-Digest"), body); err != nil {
				return "", err
			}
		case covered["digest"]:
			if err := verifyDigest(r.Header.Get("Digest"), body); err != nil {
				return "", err
			}
		default:
			return "", errors.New("RFC 9421 signature on request with body must cover content-digest or digest")
		}
	}

	ctx := r.Context()
	if ctx == nil {
		ctx = context.Background()
	}
	publicKey, err := s.keys.resolvePublicKey(ctx, chosen.KeyID, actorURI)
	if err != nil {
		return "", err
	}

	schemes := []string{"https"}
	if proto := strings.ToLower(strings.TrimSpace(r.Header.Get("X-Forwarded-Proto"))); proto == "http" {
		schemes = append(schemes, "http")
	} else if r.TLS == nil && !strings.HasPrefix(s.baseURL, "https://") {
		schemes = []string{"http", "https"}
	}

	verifyWithKey := func(pemKey string) error {
		var lastErr error
		for _, host := range candidateHosts(r, s.domain) {
			for _, scheme := range schemes {
				base, baseErr := rfc9421SignatureBase(r, chosen, host, scheme)
				if baseErr != nil {
					lastErr = baseErr
					continue
				}
				if err := verifySignatureWithAlgorithm(pemKey, chosen.Algorithm, base, sigBytes); err == nil {
					return nil
				} else {
					lastErr = err
				}
			}
		}
		return lastErr
	}

	if err := verifyWithKey(publicKey); err != nil {
		if refreshed, refreshErr := s.keys.refreshPublicKey(ctx, chosen.KeyID, actorURI); refreshErr == nil && refreshed != "" && refreshed != publicKey {
			if retryErr := verifyWithKey(refreshed); retryErr == nil {
				return actorURI, nil
			}
		}
		return "", err
	}
	return actorURI, nil
}

func parseSignatureInputs(values []string) ([]rfc9421Input, error) {
	var result []rfc9421Input
	for _, header := range values {
		for _, member := range splitOutsideQuotes(header, ',') {
			member = strings.TrimSpace(member)
			if member == "" {
				continue
			}
			eq := strings.IndexByte(member, '=')
			if eq <= 0 {
				continue
			}
			label := strings.TrimSpace(member[:eq])
			rawParams := strings.TrimSpace(member[eq+1:])
			if !strings.HasPrefix(rawParams, "(") {
				continue
			}
			closeIdx := findMatchingParen(rawParams)
			if closeIdx < 0 {
				return nil, fmt.Errorf("malformed Signature-Input inner list for %q", label)
			}
			inner := rawParams[1:closeIdx]
			paramTail := rawParams[closeIdx+1:]

			components := parseInnerListComponents(inner)
			entry := rfc9421Input{
				Label:      label,
				Components: components,
				RawParams:  rawParams,
			}
			for _, part := range splitOutsideQuotes(paramTail, ';') {
				part = strings.TrimSpace(part)
				if part == "" {
					continue
				}
				kv := strings.SplitN(part, "=", 2)
				if len(kv) != 2 {
					continue
				}
				k := strings.ToLower(strings.TrimSpace(kv[0]))
				v := strings.Trim(strings.TrimSpace(kv[1]), `"`)
				switch k {
				case "keyid":
					entry.KeyID = v
				case "alg":
					entry.Algorithm = strings.ToLower(v)
				case "created":
					entry.Created = v
				case "expires":
					entry.Expires = v
				}
			}
			result = append(result, entry)
		}
	}
	return result, nil
}

func parseRFC9421Signatures(values []string) (map[string][]byte, error) {
	result := map[string][]byte{}
	for _, header := range values {
		for _, member := range splitOutsideQuotes(header, ',') {
			member = strings.TrimSpace(member)
			if member == "" {
				continue
			}
			eq := strings.IndexByte(member, '=')
			if eq <= 0 {
				continue
			}
			label := strings.TrimSpace(member[:eq])
			val := strings.TrimSpace(member[eq+1:])
			// Strip optional structured-field parameters after the closing ':'.
			if !strings.HasPrefix(val, ":") {
				continue
			}
			end := strings.IndexByte(val[1:], ':')
			if end < 0 {
				return nil, fmt.Errorf("malformed RFC 9421 signature byte sequence for %q", label)
			}
			encoded := val[1 : 1+end]
			decoded, err := base64.StdEncoding.DecodeString(encoded)
			if err != nil {
				return nil, fmt.Errorf("RFC 9421 signature %q is not valid base64: %w", label, err)
			}
			result[label] = decoded
		}
	}
	return result, nil
}

func rfc9421SignatureBase(r *http.Request, input *rfc9421Input, host, scheme string) (string, error) {
	lines := make([]string, 0, len(input.Components)+1)
	for _, comp := range input.Components {
		var value string
		switch comp {
		case "@method":
			value = strings.ToUpper(r.Method)
		case "@authority":
			value = strings.ToLower(host)
		case "@scheme":
			value = strings.ToLower(scheme)
		case "@path":
			path := r.URL.EscapedPath()
			if path == "" {
				path = "/"
			}
			value = path
		case "@query":
			value = "?" + r.URL.RawQuery
		case "@request-target":
			value = requestTarget(r)
		case "@target-uri":
			value = strings.ToLower(scheme) + "://" + host + requestTarget(r)
		default:
			if strings.HasPrefix(comp, "@") {
				return "", fmt.Errorf("unsupported RFC 9421 derived component %q", comp)
			}
			value = headerValueForSigning(r, comp, host)
		}
		lines = append(lines, `"`+comp+`": `+value)
	}
	lines = append(lines, `"@signature-params": `+input.RawParams)
	return strings.Join(lines, "\n"), nil
}

func verifyContentDigest(header string, body []byte) error {
	if header == "" {
		return errors.New("Content-Digest header is required for a request with a body")
	}
	for _, member := range splitOutsideQuotes(header, ',') {
		member = strings.TrimSpace(member)
		eq := strings.IndexByte(member, '=')
		if eq <= 0 {
			continue
		}
		alg := strings.ToLower(strings.TrimSpace(member[:eq]))
		val := strings.TrimSpace(member[eq+1:])
		if !strings.HasPrefix(val, ":") {
			continue
		}
		end := strings.IndexByte(val[1:], ':')
		if end < 0 {
			continue
		}
		expected := val[1 : 1+end]
		switch alg {
		case "sha-256":
			sum := sha256.Sum256(body)
			if expected != base64.StdEncoding.EncodeToString(sum[:]) {
				return errors.New("Content-Digest sha-256 mismatch")
			}
			return nil
		case "sha-512":
			sum := sha512.Sum512(body)
			if expected != base64.StdEncoding.EncodeToString(sum[:]) {
				return errors.New("Content-Digest sha-512 mismatch")
			}
			return nil
		}
	}
	return errors.New("Content-Digest header has no supported sha-256 or sha-512 digest")
}

func splitOutsideQuotes(s string, sep byte) []string {
	var parts []string
	start := 0
	inQuotes := false
	escaped := false
	for i := 0; i < len(s); i++ {
		c := s[i]
		if escaped {
			escaped = false
			continue
		}
		if c == '\\' && inQuotes {
			escaped = true
			continue
		}
		if c == '"' {
			inQuotes = !inQuotes
			continue
		}
		if c == sep && !inQuotes {
			parts = append(parts, s[start:i])
			start = i + 1
		}
	}
	parts = append(parts, s[start:])
	return parts
}

func findMatchingParen(s string) int {
	inQuotes := false
	escaped := false
	for i := 0; i < len(s); i++ {
		c := s[i]
		if escaped {
			escaped = false
			continue
		}
		if c == '\\' && inQuotes {
			escaped = true
			continue
		}
		if c == '"' {
			inQuotes = !inQuotes
			continue
		}
		if c == ')' && !inQuotes {
			return i
		}
	}
	return -1
}

func parseInnerListComponents(inner string) []string {
	var result []string
	i := 0
	for i < len(inner) {
		for i < len(inner) && (inner[i] == ' ' || inner[i] == '\t') {
			i++
		}
		if i >= len(inner) {
			break
		}
		if inner[i] == '"' {
			i++
			start := i
			for i < len(inner) && inner[i] != '"' {
				if inner[i] == '\\' && i+1 < len(inner) {
					i += 2
					continue
				}
				i++
			}
			comp := strings.ToLower(inner[start:i])
			if i < len(inner) && inner[i] == '"' {
				i++
			}
			// Skip any component parameters (e.g. ;sf, ;bs) for now.
			for i < len(inner) && inner[i] != ' ' && inner[i] != '\t' {
				i++
			}
			result = append(result, comp)
		} else {
			for i < len(inner) && inner[i] != ' ' && inner[i] != '\t' {
				i++
			}
		}
	}
	return result
}

func candidateHosts(r *http.Request, domain string) []string {
	var hosts []string
	add := func(h string) {
		h = strings.TrimSpace(h)
		if h == "" {
			return
		}
		for _, existing := range hosts {
			if strings.EqualFold(existing, h) {
				return
			}
		}
		hosts = append(hosts, h)
	}
	add(r.Host)
	add(domain)
	return hosts
}

func headerValueForSigning(r *http.Request, name, host string) string {
	lower := strings.ToLower(name)
	switch lower {
	case "host":
		return host
	case "content-length":
		if values := r.Header.Values("Content-Length"); len(values) > 0 {
			return joinTrimmed(values)
		}
		if r.ContentLength >= 0 {
			return strconv.FormatInt(r.ContentLength, 10)
		}
		return ""
	default:
		return joinTrimmed(r.Header.Values(name))
	}
}

func joinTrimmed(values []string) string {
	if len(values) == 0 {
		return ""
	}
	if len(values) == 1 {
		return strings.TrimSpace(values[0])
	}
	trimmed := make([]string, len(values))
	for i, v := range values {
		trimmed[i] = strings.TrimSpace(v)
	}
	return strings.Join(trimmed, ", ")
}

func verifySignatureClock(r *http.Request, signature *signatureHeader) error {
	now := time.Now()
	if signature.Expires != "" {
		seconds, err := strconv.ParseInt(signature.Expires, 10, 64)
		if err == nil && now.After(time.Unix(seconds, 0).Add(maxClockSkew)) {
			return errors.New("request signature is expired")
		}
	}
	if signature.Created != "" {
		seconds, err := strconv.ParseInt(signature.Created, 10, 64)
		if err == nil {
			created := time.Unix(seconds, 0)
			if now.Sub(created) > maxSignatureAge {
				return errors.New("request signature is too old")
			}
			if created.Sub(now) > maxSignatureAhead {
				return errors.New("request signature is from the future")
			}
			return nil
		}
	}
	dateHeader := r.Header.Get("Date")
	if dateHeader == "" {
		return errors.New("neither date nor (created) are present")
	}
	parsed, err := http.ParseTime(dateHeader)
	if err != nil {
		return errors.New("request date header is malformed")
	}
	if now.Sub(parsed) > maxSignatureAge {
		return errors.New("request date is too old")
	}
	if parsed.Sub(now) > maxSignatureAhead {
		return errors.New("request date is from the future")
	}
	return nil
}

func verifyDigest(header string, body []byte) error {
	if header == "" {
		return errors.New("digest header is required for a request with a body")
	}
	element := strings.TrimSpace(strings.Split(header, ",")[0])
	pair := strings.SplitN(element, "=", 2)
	if len(pair) != 2 {
		return errors.New("digest header is malformed")
	}
	algorithm := strings.ToLower(strings.TrimSpace(pair[0]))
	if algorithm != "sha-256" && algorithm != "sha256" {
		return fmt.Errorf("unsupported digest algorithm %q", pair[0])
	}
	sum := sha256.Sum256(body)
	expected := strings.TrimSpace(pair[1])
	if expected != base64.StdEncoding.EncodeToString(sum[:]) {
		return errors.New("digest mismatch")
	}
	return nil
}

func requestTarget(r *http.Request) string {
	target := r.URL.EscapedPath()
	if target == "" {
		target = "/"
	}
	if r.URL.RawQuery != "" {
		target += "?" + r.URL.RawQuery
	}
	return target
}

func signingStringForRequest(r *http.Request, headers []string, host, created, expires string) string {
	lines := make([]string, 0, len(headers))
	target := requestTarget(r)
	for _, header := range headers {
		lower := strings.ToLower(header)
		var value string
		switch lower {
		case "(request-target)":
			value = strings.ToLower(r.Method) + " " + target
		case "(created)":
			value = created
		case "(expires)":
			value = expires
		default:
			value = headerValueForSigning(r, lower, host)
		}
		lines = append(lines, lower+": "+value)
	}
	return strings.Join(lines, "\n")
}

// signRequest signs an outbound request the way HttpSignature.SignRequestAsync
// does. The body must be the exact bytes that will be sent.
func (s *server) signRequest(req *http.Request, body []byte, keyID, privatePEM string, includeDigest bool) error {
	return signHTTPRequest(req, body, keyID, privatePEM, includeDigest)
}

func signHTTPRequest(req *http.Request, body []byte, keyID, privatePEM string, includeDigest bool) error {
	now := time.Now().UTC()
	req.Header.Set("Date", now.Format(http.TimeFormat))
	req.Header.Set("Host", req.URL.Host)
	if req.Host == "" {
		req.Host = req.URL.Host
	}

	headers := []string{"(request-target)", "host", "date"}
	if includeDigest && len(body) > 0 {
		sum := sha256.Sum256(body)
		req.Header.Set("Digest", "SHA-256="+base64.StdEncoding.EncodeToString(sum[:]))
		headers = append(headers, "digest")
	}
	if contentType := req.Header.Get("Content-Type"); contentType != "" {
		headers = append(headers, "content-type")
	}

	base := signingStringForRequest(req, headers, req.Host, "", "")

	privateKey, err := parsePrivateKeyPEM(privatePEM)
	if err != nil {
		return err
	}
	hash := sha256.Sum256([]byte(base))
	signature, err := rsa.SignPKCS1v15(nil, privateKey, crypto.SHA256, hash[:])
	if err != nil {
		return err
	}
	req.Header.Set("Signature", fmt.Sprintf(
		`keyId="%s",algorithm="rsa-sha256",headers="%s",signature="%s"`,
		keyID, strings.Join(headers, " "), base64.StdEncoding.EncodeToString(signature)))
	return nil
}

// signRequestAs signs with the actor's own key, falling back to the server key.
func (s *server) signRequestAs(ctx context.Context, req *http.Request, body []byte, actor *store.PublisherEntity) error {
	if actor != nil {
		if key, err := s.keys.getOrCreateActorKey(ctx, actor); err == nil && key != nil && key.PrivateKeyPEM != nil {
			return s.signRequest(req, body, key.KeyID, *key.PrivateKeyPEM, req.Method != http.MethodGet)
		}
	}
	serverKey, err := s.keys.getServerKey()
	if err != nil {
		return err
	}
	return s.signRequest(req, body, serverKey.KeyID, serverKey.PrivateKeyPEM, req.Method != http.MethodGet)
}

// ---- crypto helpers -------------------------------------------------------

func verifySignatureWithAlgorithm(publicKeyPEM, algorithm, base string, signature []byte) error {
	pub, err := parseAnyPublicKeyPEM(publicKeyPEM)
	if err != nil {
		return err
	}
	alg := strings.ToLower(strings.TrimSpace(algorithm))
	switch key := pub.(type) {
	case *rsa.PublicKey:
		switch alg {
		case "", "rsa-sha256", "rsa-v1_5-sha256", "hs2019":
			return verifyRSABytes(key, base, signature)
		case "rsa-pss-sha512":
			sum := sha512.Sum512([]byte(base))
			if err := rsa.VerifyPSS(key, crypto.SHA512, sum[:], signature, &rsa.PSSOptions{SaltLength: rsa.PSSSaltLengthEqualsHash}); err != nil {
				return fmt.Errorf("signature verification failed: %w", err)
			}
			return nil
		default:
			return fmt.Errorf("unsupported RSA signature algorithm %q", algorithm)
		}
	case ed25519.PublicKey:
		if alg != "" && alg != "ed25519" && alg != "hs2019" {
			return fmt.Errorf("unsupported Ed25519 signature algorithm %q", algorithm)
		}
		if !ed25519.Verify(key, []byte(base), signature) {
			return errors.New("signature verification failed: ed25519 verification error")
		}
		return nil
	default:
		return fmt.Errorf("unsupported public key type %T", pub)
	}
}

func verifyRSABytes(publicKey *rsa.PublicKey, base string, signature []byte) error {
	hash := sha256.Sum256([]byte(base))
	if err := rsa.VerifyPKCS1v15(publicKey, crypto.SHA256, hash[:], signature); err != nil {
		return fmt.Errorf("signature verification failed: %w", err)
	}
	return nil
}

func parsePrivateKeyPEM(value string) (*rsa.PrivateKey, error) {
	block, _ := pem.Decode([]byte(value))
	if block == nil {
		return nil, errors.New("private key is not PEM encoded")
	}
	if key, err := x509.ParsePKCS1PrivateKey(block.Bytes); err == nil {
		return key, nil
	}
	parsed, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		return nil, fmt.Errorf("parse private key: %w", err)
	}
	key, ok := parsed.(*rsa.PrivateKey)
	if !ok {
		return nil, errors.New("private key is not RSA")
	}
	return key, nil
}

func parseAnyPublicKeyPEM(value string) (any, error) {
	block, _ := pem.Decode([]byte(value))
	if block == nil {
		return nil, errors.New("public key is not PEM encoded")
	}
	if strings.Contains(value, "BEGIN RSA PUBLIC KEY") {
		return x509.ParsePKCS1PublicKey(block.Bytes)
	}
	parsed, err := x509.ParsePKIXPublicKey(block.Bytes)
	if err != nil {
		if certificate, certErr := x509.ParseCertificate(block.Bytes); certErr == nil {
			parsed = certificate.PublicKey
		} else {
			return nil, fmt.Errorf("parse public key: %w", err)
		}
	}
	return parsed, nil
}

func generateKeyPair() (privatePEM, publicPEM string, err error) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		return "", "", err
	}
	privateBlock := &pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)}
	publicDER, err := x509.MarshalPKIXPublicKey(&key.PublicKey)
	if err != nil {
		return "", "", err
	}
	publicBlock := &pem.Block{Type: "PUBLIC KEY", Bytes: publicDER}
	return string(pem.EncodeToMemory(privateBlock)), string(pem.EncodeToMemory(publicBlock)), nil
}

// readBody drains a request body once so the digest and the JSON decoder both
// see the same bytes.
func readBody(r *http.Request) ([]byte, error) {
	if r.Body == nil {
		return nil, nil
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, 4<<20))
	if err != nil {
		return nil, err
	}
	r.Body = io.NopCloser(bytes.NewReader(body))
	return body, nil
}
