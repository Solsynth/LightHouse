package authctl

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"strings"
	"testing"

	"src.solsynth.dev/sosys/stargate/model"
)

const passkeyTestRpID = "localhost"

var passkeyTestOrigins = []string{"https://app.solian.app"}

// WebAuthn authenticator-data flags.
const (
	flagUP = 0x01 // user present
	flagUV = 0x04 // user verified
	flagED = 0x80 // extension data included
)

// passkeyAuthData builds authenticator data with the rpIdHash the verifier
// must accept, the given flags byte, and a zero signature counter.
func passkeyAuthData(rpID string, flags byte) []byte {
	return passkeyAuthDataWithCounter(rpID, flags, 0)
}

// passkeyAuthDataWithCounter builds authenticator data with an explicit
// signature counter (bytes 33-36, big endian).
func passkeyAuthDataWithCounter(rpID string, flags byte, counter uint32) []byte {
	authData := make([]byte, 37)
	hash := sha256.Sum256([]byte(rpID))
	copy(authData[:32], hash[:])
	authData[32] = flags
	authData[33] = byte(counter >> 24)
	authData[34] = byte(counter >> 16)
	authData[35] = byte(counter >> 8)
	authData[36] = byte(counter)
	return authData
}

// verifyAssertion adapts the two-value verifier to the boolean the test
// assertions compare against.
func verifyAssertion(cred *model.PasskeyCredential, credentialID, cJSON, aData, sig, storedChallenge, rpID string, origins []string) bool {
	_, ok := verifyPasskeyAssertionSignature(cred, credentialID, cJSON, aData, sig, storedChallenge, rpID, origins)
	return ok
}

// navigator.credentials.get: the 32-byte digest
//
//	SHA-256(authenticatorData || SHA-256(clientDataJSON))
//
// over the FULL authenticator data (WebAuthn §7.2 Step 16 — the same
// construction go-webauthn verifies). It returns the assertion fields in the
// base64url form the client submits to the complete endpoints.
func signAssertion(t *testing.T, priv *ecdsa.PrivateKey, authData []byte, clientDataJSON string, rawSignature bool) (clientDataJson, authenticatorData, signature string) {
	t.Helper()
	innerHash := sha256.Sum256([]byte(clientDataJSON))
	toSign := make([]byte, 0, len(authData)+len(innerHash))
	toSign = append(toSign, authData...)
	toSign = append(toSign, innerHash[:]...)
	digest := sha256.Sum256(toSign)
	var sig []byte
	if rawSignature {
		// Raw IEEE P1363 r||s layout (64 bytes), used by some authenticators.
		r, s, err := ecdsa.Sign(rand.Reader, priv, digest[:])
		if err != nil {
			t.Fatal(err)
		}
		sig = make([]byte, 64)
		r.FillBytes(sig[:32])
		s.FillBytes(sig[32:])
	} else {
		var err error
		sig, err = ecdsa.SignASN1(rand.Reader, priv, digest[:])
		if err != nil {
			t.Fatal(err)
		}
	}
	return base64.RawURLEncoding.EncodeToString([]byte(clientDataJSON)),
		base64.RawURLEncoding.EncodeToString(authData),
		base64.RawURLEncoding.EncodeToString(sig)
}

// TestVerifyPasskeyAssertionSignature pins the assertion verification
// contract that was broken in prod ("fail assertion"): the signature is
// checked over the 32-byte digest SHA-256(authenticatorData ||
// SHA-256(clientDataJSON)) — the full authenticator data, hashed — the
// clientDataJSON must be a webauthn.get ceremony echoing the stored
// challenge, both UserPresent and UserVerified must be set, and both DER and
// raw r||s signature layouts are accepted.
func TestVerifyPasskeyAssertionSignature(t *testing.T) {
	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	x := make([]byte, 32)
	y := make([]byte, 32)
	priv.PublicKey.X.FillBytes(x)
	priv.PublicKey.Y.FillBytes(y)
	credentialID := "test-credential-id"
	cred := &model.PasskeyCredential{
		CredentialId: base64.StdEncoding.EncodeToString([]byte(credentialID)),
		PublicKeyX:   x,
		PublicKeyY:   y,
	}

	storedChallenge := base64.RawURLEncoding.EncodeToString(make([]byte, 32))
	authData := passkeyAuthData(passkeyTestRpID, flagUP|flagUV)

	clientDataJSON, err := json.Marshal(map[string]any{
		"type":      "webauthn.get",
		"challenge": storedChallenge,
		"origin":    "https://app.solian.app",
	})
	if err != nil {
		t.Fatal(err)
	}

	t.Run("accepts a valid DER assertion", func(t *testing.T) {
		cJSON, aData, sig := signAssertion(t, priv, authData, string(clientDataJSON), false)
		if !verifyAssertion(cred, cred.CredentialId, cJSON, aData, sig, storedChallenge, passkeyTestRpID, passkeyTestOrigins) {
			t.Fatal("verifyPasskeyAssertionSignature rejected a valid assertion")
		}
	})

	t.Run("accepts a raw r||s signature", func(t *testing.T) {
		cJSON, aData, sig := signAssertion(t, priv, authData, string(clientDataJSON), true)
		if !verifyAssertion(cred, cred.CredentialId, cJSON, aData, sig, storedChallenge, passkeyTestRpID, passkeyTestOrigins) {
			t.Fatal("verifyPasskeyAssertionSignature rejected a raw r||s signature")
		}
	})

	t.Run("rejects a tampered signature", func(t *testing.T) {
		cJSON, aData, sig := signAssertion(t, priv, authData, string(clientDataJSON), false)
		raw := base64.RawURLEncoding.DecodeString
		sigBytes, err := raw(sig)
		if err != nil {
			t.Fatal(err)
		}
		sigBytes[0] ^= 0x01
		tampered := base64.RawURLEncoding.EncodeToString(sigBytes)
		if verifyAssertion(cred, cred.CredentialId, cJSON, aData, tampered, storedChallenge, passkeyTestRpID, passkeyTestOrigins) {
			t.Fatal("verifyPasskeyAssertionSignature accepted a tampered signature")
		}
	})

	t.Run("rejects a mismatched credential id", func(t *testing.T) {
		cJSON, aData, sig := signAssertion(t, priv, authData, string(clientDataJSON), false)
		other := base64.StdEncoding.EncodeToString([]byte("some-other-credential"))
		if verifyAssertion(cred, other, cJSON, aData, sig, storedChallenge, passkeyTestRpID, passkeyTestOrigins) {
			t.Fatal("verifyPasskeyAssertionSignature accepted a mismatched credential id")
		}
	})

	t.Run("rejects a challenge mismatch echoed in clientDataJSON", func(t *testing.T) {
		otherChallenge := make([]byte, 32)
		otherChallenge[0] = 0x01
		badClientDataJSON, err := json.Marshal(map[string]any{
			"type":      "webauthn.get",
			"challenge": base64.RawURLEncoding.EncodeToString(otherChallenge),
			"origin":    "https://app.solian.app",
		})
		if err != nil {
			t.Fatal(err)
		}
		cJSON, aData, sig := signAssertion(t, priv, authData, string(badClientDataJSON), false)
		if verifyAssertion(cred, cred.CredentialId, cJSON, aData, sig, storedChallenge, passkeyTestRpID, passkeyTestOrigins) {
			t.Fatal("verifyPasskeyAssertionSignature accepted a challenge mismatch")
		}
	})

	t.Run("rejects a missing UserPresent flag", func(t *testing.T) {
		noUP := passkeyAuthData(passkeyTestRpID, flagUV)
		cJSON, aData, sig := signAssertion(t, priv, noUP, string(clientDataJSON), false)
		if verifyAssertion(cred, cred.CredentialId, cJSON, aData, sig, storedChallenge, passkeyTestRpID, passkeyTestOrigins) {
			t.Fatal("verifyPasskeyAssertionSignature accepted an assertion without UserPresent")
		}
	})

	t.Run("rejects a missing UserVerified flag", func(t *testing.T) {
		noUV := passkeyAuthData(passkeyTestRpID, flagUP)
		cJSON, aData, sig := signAssertion(t, priv, noUV, string(clientDataJSON), false)
		if verifyAssertion(cred, cred.CredentialId, cJSON, aData, sig, storedChallenge, passkeyTestRpID, passkeyTestOrigins) {
			t.Fatal("verifyPasskeyAssertionSignature accepted an assertion without UserVerified")
		}
	})

	t.Run("rejects a non-webauthn.get ceremony type", func(t *testing.T) {
		badType, err := json.Marshal(map[string]any{
			"type":      "webauthn.create",
			"challenge": storedChallenge,
			"origin":    "https://app.solian.app",
		})
		if err != nil {
			t.Fatal(err)
		}
		cJSON, aData, sig := signAssertion(t, priv, authData, string(badType), false)
		if verifyAssertion(cred, cred.CredentialId, cJSON, aData, sig, storedChallenge, passkeyTestRpID, passkeyTestOrigins) {
			t.Fatal("verifyPasskeyAssertionSignature accepted a non-assertion ceremony")
		}
	})

	t.Run("accepts authenticator data with extensions (ED flag)", func(t *testing.T) {
		// Authenticators that emit extension data (e.g. the platform
		// authenticator's uv/prf handling) return authData longer than 37
		// bytes; the signature covers the FULL data, so truncation to [:37]
		// must not happen.
		extAuthData := passkeyAuthData(passkeyTestRpID, flagUP|flagUV|flagED)
		extAuthData = append(extAuthData, 1, 2, 3, 4, 5, 6, 7, 8)
		cJSON, aData, sig := signAssertion(t, priv, extAuthData, string(clientDataJSON), false)
		if !verifyAssertion(cred, cred.CredentialId, cJSON, aData, sig, storedChallenge, passkeyTestRpID, passkeyTestOrigins) {
			t.Fatal("verifyPasskeyAssertionSignature rejected a valid assertion with extension data")
		}
	})
	t.Run("rejects a credential registered for another relying party", func(t *testing.T) {
		otherRpData := passkeyAuthData("evil.example", flagUP|flagUV)
		cJSON, aData, sig := signAssertion(t, priv, otherRpData, string(clientDataJSON), false)
		if verifyAssertion(cred, cred.CredentialId, cJSON, aData, sig, storedChallenge, passkeyTestRpID, passkeyTestOrigins) {
			t.Fatal("verifyPasskeyAssertionSignature accepted a mismatched rpIdHash")
		}
	})

	t.Run("rejects an assertion from an unlisted origin", func(t *testing.T) {
		badOrigin, err := json.Marshal(map[string]any{
			"type":      "webauthn.get",
			"challenge": storedChallenge,
			"origin":    "https://evil.example",
		})
		if err != nil {
			t.Fatal(err)
		}
		cJSON, aData, sig := signAssertion(t, priv, authData, string(badOrigin), false)
		if verifyAssertion(cred, cred.CredentialId, cJSON, aData, sig, storedChallenge, passkeyTestRpID, passkeyTestOrigins) {
			t.Fatal("verifyPasskeyAssertionSignature accepted an unlisted origin")
		}
	})

	t.Run("rejects an assertion without an origin", func(t *testing.T) {
		noOrigin, err := json.Marshal(map[string]any{
			"type":      "webauthn.get",
			"challenge": storedChallenge,
		})
		if err != nil {
			t.Fatal(err)
		}
		cJSON, aData, sig := signAssertion(t, priv, authData, string(noOrigin), false)
		if verifyAssertion(cred, cred.CredentialId, cJSON, aData, sig, storedChallenge, passkeyTestRpID, passkeyTestOrigins) {
			t.Fatal("verifyPasskeyAssertionSignature accepted an assertion without an origin")
		}
	})
}

// TestVerifyPasskeyAssertionCounter pins clone detection: once a credential
// has a non-zero stored counter, an assertion whose counter does not advance
// (including an exact replay of the previous assertion) is rejected, while a
// higher counter is accepted.
func TestVerifyPasskeyAssertionCounter(t *testing.T) {
	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	x := make([]byte, 32)
	y := make([]byte, 32)
	priv.PublicKey.X.FillBytes(x)
	priv.PublicKey.Y.FillBytes(y)
	cred := &model.PasskeyCredential{
		CredentialId: base64.StdEncoding.EncodeToString([]byte("counter-credential")),
		PublicKeyX:   x,
		PublicKeyY:   y,
		Counter:      10,
	}
	storedChallenge := base64.RawURLEncoding.EncodeToString(make([]byte, 32))
	clientDataJSON, _ := json.Marshal(map[string]any{
		"type":      "webauthn.get",
		"challenge": storedChallenge,
		"origin":    "https://app.solian.app",
	})

	cJSON, aData, sig := signAssertion(t, priv, passkeyAuthDataWithCounter(passkeyTestRpID, flagUP|flagUV, 10), string(clientDataJSON), false)
	if verifyAssertion(cred, cred.CredentialId, cJSON, aData, sig, storedChallenge, passkeyTestRpID, passkeyTestOrigins) {
		t.Fatal("verifyPasskeyAssertionSignature accepted a non-advancing signature counter")
	}

	cJSON, aData, sig = signAssertion(t, priv, passkeyAuthDataWithCounter(passkeyTestRpID, flagUP|flagUV, 11), string(clientDataJSON), false)
	if !verifyAssertion(cred, cred.CredentialId, cJSON, aData, sig, storedChallenge, passkeyTestRpID, passkeyTestOrigins) {
		t.Fatal("verifyPasskeyAssertionSignature rejected an advancing signature counter")
	}
}

// TestVerifyPasskeyAssertionSignatureKeySize guards against signers whose
// P-256 public key coordinates are not exactly 32 bytes (leading zeros
// stripped): the byte-wise SetBytes construction must still verify.
func TestVerifyPasskeyAssertionSignatureKeySize(t *testing.T) {
	// Pick a secret whose public X coordinate has leading zero bytes, so the
	// stored x/y are shorter than 32 bytes.
	var priv *ecdsa.PrivateKey
	for {
		k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		if err != nil {
			t.Fatal(err)
		}
		if len(k.PublicKey.X.Bytes()) < 32 {
			priv = k
			break
		}
	}
	xBytes := priv.PublicKey.X.Bytes() // < 32 bytes
	yBytes := priv.PublicKey.Y.Bytes()
	if len(xBytes) >= 32 {
		t.Fatalf("expected short X coordinate, got %d bytes", len(xBytes))
	}
	cred := &model.PasskeyCredential{
		CredentialId: base64.StdEncoding.EncodeToString([]byte("id")),
		PublicKeyX:   xBytes,
		PublicKeyY:   yBytes,
	}
	storedChallenge := base64.RawURLEncoding.EncodeToString(make([]byte, 32))
	authData := passkeyAuthData(passkeyTestRpID, flagUP|flagUV)
	clientDataJSON, _ := json.Marshal(map[string]any{
		"type":      "webauthn.get",
		"challenge": storedChallenge,
		"origin":    "https://app.solian.app",
	})
	cJSON, aData, sig := signAssertion(t, priv, authData, string(clientDataJSON), false)
	if !verifyAssertion(cred, cred.CredentialId, cJSON, aData, sig, storedChallenge, passkeyTestRpID, passkeyTestOrigins) {
		t.Fatal("verifyPasskeyAssertionSignature rejected a valid assertion with short coordinates")
	}
}

// TestPasskeyCredentialDescriptorID pins the wire format of passkey descriptor
// ids. They are stored as standard base64, but WebAuthn JSON — and the Flutter
// passkeys client — require unpadded base64url. Sending the padded form made
// the client throw "Please make sure that all the CredentialIDs are a valid
// Base64URL encoded string without padding" before the system sheet appeared.
func TestPasskeyCredentialDescriptorID(t *testing.T) {
	raw := []byte{0xfb, 0xef, 0xbe, 0xad, 0xde, 0xad, 0xbe, 0xef, 0x00, 0x01, 0x02}
	stored := base64.StdEncoding.EncodeToString(raw)

	id, ok := passkeyCredentialDescriptorID(stored)
	if !ok {
		t.Fatal("expected stored standard-base64 credential id to decode")
	}
	want := base64.RawURLEncoding.EncodeToString(raw)
	if id != want {
		t.Fatalf("descriptor id = %q, want %q", id, want)
	}
	if strings.ContainsAny(id, "=+/") {
		t.Fatalf("descriptor id %q is not unpadded base64url", id)
	}
	decoded, err := base64.RawURLEncoding.DecodeString(id)
	if err != nil || !bytes.Equal(decoded, raw) {
		t.Fatalf("descriptor id %q does not round-trip: %v", id, err)
	}

	// Clients that already send base64url must keep working unchanged.
	if again, ok := passkeyCredentialDescriptorID(id); !ok || again != id {
		t.Fatalf("base64url input not preserved: %q, %v", again, ok)
	}
	if _, ok := passkeyCredentialDescriptorID("not base64!"); ok {
		t.Fatal("expected invalid credential id to be rejected")
	}
}
