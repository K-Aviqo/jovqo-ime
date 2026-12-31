package ota

import (
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
)

// JOVQO OTA Signature v1 (Ed25519) — shared specification across all JOVQO products.
const (
	SignatureScheme      = "jovqo-ota-v1"
	DefaultSigningKeyID  = "jovqo-ota-v1"
	maxSignatureDocBytes = 16 << 10
)

var (
	ErrMissingSignature  = errors.New("ota: release signature is missing; refusing to update")
	ErrBadSignatureFile  = errors.New("ota: release signature document is malformed; refusing to update")
	ErrInvalidSignature  = errors.New("ota: Ed25519 signature verification failed; download deleted")
	ErrUnknownSigningKey = errors.New("ota: unknown OTA signing key_id; refusing to update")
	ErrRevokedSigningKey = errors.New("ota: OTA signing key_id has been revoked; refusing to update")
)

// DefaultTrustedPublicKeys holds compiled-in release public keys (key_id -> 32-byte Ed25519 key).
// Private signing keys are NEVER committed to the repository.
var DefaultTrustedPublicKeys = map[string]ed25519.PublicKey{}

// DefaultRevokedKeyIDs lists any key IDs permanently revoked across releases.
var DefaultRevokedKeyIDs = map[string]bool{}

var keyIDRe = regexp.MustCompile(`^[A-Za-z0-9._-]{1,64}$`)

// BuildSignaturePayload produces the canonical UTF-8 payload signed by Ed25519,
// identical byte-for-byte across JOVQO VPN, IME, Browser, and Driver Manager.
func BuildSignaturePayload(repo, version, asset, sha256Hex string) []byte {
	cleanVer := strings.TrimPrefix(strings.TrimPrefix(strings.TrimSpace(version), "v"), "V")
	cleanSHA := strings.ToLower(strings.TrimSpace(sha256Hex))
	cleanSHA = strings.TrimPrefix(cleanSHA, "sha256:")
	return []byte(fmt.Sprintf("%s\nrepo=%s\nversion=%s\nasset=%s\nsha256=%s\n",
		SignatureScheme,
		strings.TrimSpace(repo),
		cleanVer,
		strings.TrimSpace(asset),
		cleanSHA,
	))
}

// ParseEd25519PublicKey decodes a 32-byte Ed25519 public key from hex or base64.
func ParseEd25519PublicKey(encoded string) (ed25519.PublicKey, error) {
	s := strings.TrimSpace(encoded)
	if len(s) == 64 {
		if raw, err := hex.DecodeString(s); err == nil && len(raw) == ed25519.PublicKeySize {
			return ed25519.PublicKey(raw), nil
		}
	}
	if raw, err := decodeBase64Flexible(s); err == nil && len(raw) == ed25519.PublicKeySize {
		return ed25519.PublicKey(raw), nil
	}
	return nil, fmt.Errorf("ota: invalid Ed25519 public key encoding")
}

func decodeBase64Flexible(s string) ([]byte, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil, errors.New("empty base64")
	}
	if raw, err := base64.StdEncoding.DecodeString(s); err == nil {
		return raw, nil
	}
	return base64.RawStdEncoding.DecodeString(s)
}

func decodeSignatureBytes(sigB64 string) ([]byte, error) {
	raw, err := decodeBase64Flexible(sigB64)
	if err != nil || len(raw) != ed25519.SignatureSize {
		return nil, ErrBadSignatureFile
	}
	return raw, nil
}

// SignatureDocument is the standard JSON serialization of a .sig companion file.
type SignatureDocument struct {
	Scheme    string `json:"scheme,omitempty"`
	Alg       string `json:"alg,omitempty"`
	KeyID     string `json:"key_id"`
	Signature string `json:"signature"`
	Repo      string `json:"repo,omitempty"`
	Version   string `json:"version,omitempty"`
	Asset     string `json:"asset,omitempty"`
	SHA256    string `json:"sha256,omitempty"`
}

// SignPayload signs the canonical OTA payload with an Ed25519 private key and
// returns a ready-to-publish SignatureDocument.
func SignPayload(priv ed25519.PrivateKey, repo, version, asset, sha256Hex, keyID string) SignatureDocument {
	if strings.TrimSpace(keyID) == "" {
		keyID = DefaultSigningKeyID
	}
	payload := BuildSignaturePayload(repo, version, asset, sha256Hex)
	sig := ed25519.Sign(priv, payload)
	return SignatureDocument{
		Scheme:    SignatureScheme,
		Alg:       "ed25519",
		KeyID:     keyID,
		Signature: base64.StdEncoding.EncodeToString(sig),
		Repo:      strings.TrimSpace(repo),
		Version:   strings.TrimPrefix(strings.TrimPrefix(strings.TrimSpace(version), "v"), "V"),
		Asset:     strings.TrimSpace(asset),
		SHA256:    strings.ToLower(strings.TrimPrefix(strings.TrimSpace(sha256Hex), "sha256:")),
	}
}

// ParseSignatureDocument parses a .sig file in either JSON format or
// compact `<key_id>:<base64>` / `<base64>` text format.
func ParseSignatureDocument(raw []byte) (keyID string, sigB64 string, err error) {
	text := strings.TrimSpace(string(raw))
	if text == "" {
		return "", "", ErrBadSignatureFile
	}
	if strings.HasPrefix(text, "{") {
		var doc SignatureDocument
		if jerr := json.Unmarshal([]byte(text), &doc); jerr != nil {
			return "", "", ErrBadSignatureFile
		}
		alg := strings.ToLower(strings.TrimSpace(doc.Alg))
		if alg != "" && alg != "ed25519" {
			return "", "", ErrBadSignatureFile
		}
		keyID = strings.TrimSpace(doc.KeyID)
		if keyID == "" {
			keyID = DefaultSigningKeyID
		}
		sigB64 = strings.TrimSpace(doc.Signature)
	} else {
		firstLine := strings.TrimSpace(strings.Split(text, "\n")[0])
		if idx := strings.IndexByte(firstLine, ':'); idx >= 0 {
			keyID = strings.TrimSpace(firstLine[:idx])
			sigB64 = strings.TrimSpace(firstLine[idx+1:])
		} else {
			keyID = DefaultSigningKeyID
			sigB64 = firstLine
		}
	}
	if !keyIDRe.MatchString(keyID) {
		return "", "", ErrBadSignatureFile
	}
	if _, serr := decodeSignatureBytes(sigB64); serr != nil {
		return "", "", ErrBadSignatureFile
	}
	return keyID, sigB64, nil
}

// VerifyPayloadSignature verifies an Ed25519 OTA signature against trustedKeys and revokedKeys.
func VerifyPayloadSignature(
	repo, version, asset, sha256Hex, sigB64, keyID string,
	trustedKeys map[string]ed25519.PublicKey,
	revokedKeys map[string]bool,
) error {
	if strings.TrimSpace(sigB64) == "" {
		return ErrMissingSignature
	}
	kid := strings.TrimSpace(keyID)
	if kid == "" {
		kid = DefaultSigningKeyID
	}
	if !keyIDRe.MatchString(kid) {
		return ErrBadSignatureFile
	}
	if DefaultRevokedKeyIDs[kid] || (revokedKeys != nil && revokedKeys[kid]) {
		return fmt.Errorf("%w (%s)", ErrRevokedSigningKey, kid)
	}
	sigBytes, err := decodeSignatureBytes(sigB64)
	if err != nil {
		return err
	}
	ring := trustedKeys
	if ring == nil {
		ring = DefaultTrustedPublicKeys
	}
	pub, ok := ring[kid]
	if !ok || len(pub) != ed25519.PublicKeySize {
		return fmt.Errorf("%w (%s)", ErrUnknownSigningKey, kid)
	}
	payload := BuildSignaturePayload(repo, version, asset, sha256Hex)
	if !ed25519.Verify(pub, payload, sigBytes) {
		return ErrInvalidSignature
	}
	return nil
}

func (c *Client) signatureEnforced(info Result) bool {
	if c != nil && (c.RequireSignature || len(c.TrustedPublicKeys) > 0) {
		return true
	}
	if len(DefaultTrustedPublicKeys) > 0 {
		return true
	}
	return strings.TrimSpace(info.Signature) != "" || strings.TrimSpace(info.SigURL) != ""
}

func (c *Client) fetchSignature(ctx context.Context, sigURL, fallbackSigURL string) (string, string, error) {
	cands := c.sourceCandidates(sigURL)
	if fallbackSigURL != "" {
		cands = mergeCandidates(cands, c.sourceCandidates(fallbackSigURL))
	}
	var failures []string
	allBadFormat := len(cands) > 0
	for _, cand := range cands {
		if ctx.Err() != nil {
			return "", "", ctx.Err()
		}
		kid, sig, err := c.fetchSignatureAttempt(ctx, cand)
		if err == nil {
			return kid, sig, nil
		}
		if !errors.Is(err, ErrBadSignatureFile) {
			allBadFormat = false
		}
		failures = append(failures, cand.name+": "+err.Error())
		if ctx.Err() != nil {
			return "", "", ctx.Err()
		}
	}
	if allBadFormat {
		return "", "", fmt.Errorf("%w (%s)", ErrBadSignatureFile, strings.Join(failures, "; "))
	}
	return "", "", fmt.Errorf("%w (%s)", ErrMissingSignature, strings.Join(failures, "; "))
}

func (c *Client) fetchSignatureAttempt(ctx context.Context, cand sourceCandidate) (string, string, error) {
	if err := validateURL(cand.url); err != nil {
		return "", "", err
	}
	attemptCtx, cancel := context.WithTimeout(ctx, c.attemptTimeout(cand.mirror))
	defer cancel()
	req, err := http.NewRequestWithContext(attemptCtx, http.MethodGet, cand.url, nil)
	if err != nil {
		return "", "", err
	}
	req.Header.Set("User-Agent", c.userAgent())
	resp, err := c.httpClient().Do(req)
	if err != nil {
		return "", "", fmt.Errorf("signature download failed: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
		return "", "", fmt.Errorf("signature download returned HTTP %d", resp.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxSignatureDocBytes))
	if err != nil {
		return "", "", err
	}
	return ParseSignatureDocument(raw)
}
