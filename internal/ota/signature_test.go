package ota

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func genKeyPair(t *testing.T) (ed25519.PublicKey, ed25519.PrivateKey) {
	t.Helper()
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("GenerateKey: %v", err)
	}
	return pub, priv
}

func TestOTASignatureR2ManifestApplyAndRollback(t *testing.T) {
	pub1, priv1 := genKeyPair(t)
	pkg := makePkg(t, map[string]string{
		"JOVQO-IME.exe":     "NEW-SIGNED-IME-v9.9.9",
		"JOVQO-TSF-x64.dll": "NEW-SIGNED-DLL-v9.9.9",
	})
	pkgSHA := sha256Hex(pkg)
	signed := SignPayload(priv1, Repo, "9.9.9", r2Asset, pkgSHA, "jovqo-ota-v1")

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/ota/jovqo-ime.json":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"version":   "9.9.9",
				"asset":     r2Asset,
				"sha256":    pkgSHA,
				"size":      len(pkg),
				"notes":     "Signed IME release",
				"key_id":    signed.KeyID,
				"signature": signed.Signature,
			})
		case "/ota/files/jovqo-ime/9.9.9/" + r2Asset + ".sha256":
			_, _ = fmt.Fprintf(w, "%s  %s\n", pkgSHA, r2Asset)
		case "/ota/files/jovqo-ime/9.9.9/" + r2Asset:
			_, _ = w.Write(pkg)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	client := &Client{
		R2BaseURL:         srv.URL + "/ota",
		LatestURL:         srv.URL + "/nope-latest",
		AtomURL:           srv.URL + "/nope-atom",
		MirrorPrefixes:    []string{},
		ManifestURLs:      []string{},
		TrustedPublicKeys: map[string]ed25519.PublicKey{"jovqo-ota-v1": pub1},
		RequireSignature:  true,
	}

	res := client.CheckLatestContext(t.Context(), "1.3.3")
	if res.Status != StatusUpdate || res.Signature != signed.Signature || res.KeyID != "jovqo-ota-v1" {
		t.Fatalf("unexpected signed check result: %+v", res)
	}

	dlDir := t.TempDir()
	staged, err := client.DownloadVerifiedContext(t.Context(), res, dlDir)
	if err != nil {
		t.Fatalf("signed DownloadVerifiedContext: %v", err)
	}

	installDir := t.TempDir()
	_ = os.WriteFile(filepath.Join(installDir, "JOVQO-IME.exe"), []byte("OLD-IME-v1.3.3"), 0o644)
	_ = os.WriteFile(filepath.Join(installDir, "JOVQO-TSF-x64.dll"), []byte("OLD-DLL-v1.3.3"), 0o644)

	applied, err := Apply(ApplyOptions{Confirmed: true, StagedPath: staged, InstallDir: installDir})
	if err != nil || !applied.Replaced {
		t.Fatalf("Apply signed pkg failed: applied=%+v err=%v", applied, err)
	}
	gotExe, _ := os.ReadFile(filepath.Join(installDir, "JOVQO-IME.exe"))
	if string(gotExe) != "NEW-SIGNED-IME-v9.9.9" {
		t.Fatalf("expected updated exe, got %q", string(gotExe))
	}

	// Explicit OTA rollback verification via RestoreBackups
	if err := RestoreBackups(installDir, applied.BackupSuffix); err != nil {
		t.Fatalf("RestoreBackups: %v", err)
	}
	gotExe, _ = os.ReadFile(filepath.Join(installDir, "JOVQO-IME.exe"))
	gotDll, _ := os.ReadFile(filepath.Join(installDir, "JOVQO-TSF-x64.dll"))
	if string(gotExe) != "OLD-IME-v1.3.3" || string(gotDll) != "OLD-DLL-v1.3.3" {
		t.Fatalf("rollback mismatch: exe=%q dll=%q", string(gotExe), string(gotDll))
	}
}

func TestOTACompanionSigFileAndKeyRotation(t *testing.T) {
	pub1, _ := genKeyPair(t)
	pub2, priv2 := genKeyPair(t)
	pkg := makePkg(t, map[string]string{"JOVQO-IME.exe": "ROTATED-KEY-EXE"})
	pkgSHA := sha256Hex(pkg)
	signed := SignPayload(priv2, Repo, "9.9.9", r2Asset, pkgSHA, "jovqo-ota-v2")
	sigJSON, _ := json.Marshal(signed)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, ".sha256"):
			_, _ = fmt.Fprintf(w, "%s  %s\n", pkgSHA, r2Asset)
		case strings.HasSuffix(r.URL.Path, ".sig"):
			_, _ = w.Write(sigJSON)
		case strings.HasSuffix(r.URL.Path, ".zip"):
			_, _ = w.Write(pkg)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	client := &Client{
		NoR2:              true,
		MirrorPrefixes:    []string{},
		TrustedPublicKeys: map[string]ed25519.PublicKey{"jovqo-ota-v1": pub1, "jovqo-ota-v2": pub2},
		RevokedKeyIDs:     map[string]bool{"jovqo-ota-v1": true},
		RequireSignature:  true,
	}
	info := Result{
		Status:        StatusUpdate,
		LatestVersion: "9.9.9",
		AssetName:     r2Asset,
		DownloadURL:   srv.URL + "/" + r2Asset,
		SHA256URL:     srv.URL + "/" + r2Asset + ".sha256",
		SigURL:        srv.URL + "/" + r2Asset + ".sig",
		Updatable:     true,
	}
	path, err := client.DownloadVerifiedContext(t.Context(), info, t.TempDir())
	if err != nil {
		t.Fatalf("expected rotated key v2 to succeed, got err=%v", err)
	}
	if _, serr := os.Stat(path); serr != nil {
		t.Fatalf("verified package missing: %v", serr)
	}
}

func TestOTASignatureRejectionMatrixDeletesResidual(t *testing.T) {
	pub1, priv1 := genKeyPair(t)
	pkg := makePkg(t, map[string]string{"JOVQO-IME.exe": "TARGET-PKG"})
	pkgSHA := sha256Hex(pkg)
	goodSig := SignPayload(priv1, Repo, "9.9.9", r2Asset, pkgSHA, "jovqo-ota-v1")

	badRaw, _ := base64.StdEncoding.DecodeString(goodSig.Signature)
	badRaw[0] ^= 0xFF
	tamperedB64 := base64.StdEncoding.EncodeToString(badRaw)
	crossRepo := SignPayload(priv1, "K-Aviqo/jovqo-vpn", "9.9.9", r2Asset, pkgSHA, "jovqo-ota-v1")
	downgrade := SignPayload(priv1, Repo, "9.9.8", r2Asset, pkgSHA, "jovqo-ota-v1")

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, ".sha256"):
			_, _ = fmt.Fprintf(w, "%s  %s\n", pkgSHA, r2Asset)
		case strings.HasSuffix(r.URL.Path, ".zip"):
			_, _ = w.Write(pkg)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	cases := []struct {
		name      string
		sig       string
		kid       string
		revoked   map[string]bool
		wantErrIs error
	}{
		{"tampered_sig", tamperedB64, "jovqo-ota-v1", nil, ErrInvalidSignature},
		{"cross_repo_replay", crossRepo.Signature, "jovqo-ota-v1", nil, ErrInvalidSignature},
		{"version_replay", downgrade.Signature, "jovqo-ota-v1", nil, ErrInvalidSignature},
		{"unknown_key", goodSig.Signature, "unknown-v99", nil, ErrUnknownSigningKey},
		{"revoked_key", goodSig.Signature, "jovqo-ota-v1", map[string]bool{"jovqo-ota-v1": true}, ErrRevokedSigningKey},
		{"missing_sig", "", "jovqo-ota-v1", nil, ErrMissingSignature},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			client := &Client{
				NoR2:              true,
				MirrorPrefixes:    []string{},
				TrustedPublicKeys: map[string]ed25519.PublicKey{"jovqo-ota-v1": pub1},
				RevokedKeyIDs:     tc.revoked,
				RequireSignature:  true,
			}
			info := Result{
				Status:        StatusUpdate,
				LatestVersion: "9.9.9",
				AssetName:     r2Asset,
				DownloadURL:   srv.URL + "/" + r2Asset,
				SHA256URL:     srv.URL + "/" + r2Asset + ".sha256",
				Signature:     tc.sig,
				KeyID:         tc.kid,
				Updatable:     true,
			}
			dir := t.TempDir()
			_, err := client.DownloadVerifiedContext(t.Context(), info, dir)
			if !errors.Is(err, tc.wantErrIs) {
				t.Fatalf("case %s: got err=%v, want %v", tc.name, err, tc.wantErrIs)
			}
			entries, _ := os.ReadDir(dir)
			if len(entries) != 0 {
				t.Fatalf("case %s: residual files left behind: %+v", tc.name, entries)
			}
		})
	}
}
