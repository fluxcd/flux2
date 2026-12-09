/*
Copyright 2026 The Flux authors

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/

package plugin

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	plugintypes "github.com/fluxcd/flux2/v2/pkg/plugin"
)

func TestInstallOverSymlinkDoesNotModifyTarget(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlinks require elevated privileges on Windows")
	}

	newContent := []byte("#!/bin/sh\necho installed plugin")
	checksum := fmt.Sprintf("sha256:%x", sha256.Sum256(newContent))

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write(newContent)
	}))
	defer server.Close()

	pluginDir := t.TempDir()

	// A locally built plugin living outside the plugin dir, linked into it.
	targetPath := filepath.Join(t.TempDir(), "flux-validate-dev")
	targetContent := []byte("#!/bin/sh\necho local dev build")
	if err := os.WriteFile(targetPath, targetContent, 0o755); err != nil {
		t.Fatal(err)
	}
	linkPath := filepath.Join(pluginDir, "flux-validate")
	if err := os.Symlink(targetPath, linkPath); err != nil {
		t.Fatal(err)
	}

	manifest := &plugintypes.Manifest{Name: "validate", Bin: "flux-validate"}
	pv := &plugintypes.Version{Version: "1.2.3"}
	plat := &plugintypes.Platform{
		OS:       runtime.GOOS,
		Arch:     runtime.GOARCH,
		URL:      server.URL + "/download/flux-validate",
		Checksum: checksum,
	}

	installer := &Installer{HTTPClient: server.Client()}
	if err := installer.Install(pluginDir, manifest, pv, plat); err != nil {
		t.Fatalf("install failed: %v", err)
	}

	got, err := os.ReadFile(targetPath)
	if err != nil {
		t.Fatalf("reading symlink target: %v", err)
	}
	if !bytes.Equal(got, targetContent) {
		t.Errorf("install wrote through the symlink and modified its target: got %q, want %q", got, targetContent)
	}

	installed, err := os.ReadFile(linkPath)
	if err != nil {
		t.Fatalf("reading installed plugin: %v", err)
	}
	if !bytes.Equal(installed, newContent) {
		t.Errorf("installed plugin content mismatch: got %q, want %q", installed, newContent)
	}
}

type failingReader struct {
	data []byte
	read bool
}

func (r *failingReader) Read(p []byte) (int, error) {
	if !r.read {
		r.read = true
		return copy(p, r.data), nil
	}
	return 0, fmt.Errorf("simulated read failure")
}

func TestWriteStreamToFileFailureKeepsExistingBinary(t *testing.T) {
	dir := t.TempDir()
	destPath := filepath.Join(dir, "flux-validate")
	original := []byte("#!/bin/sh\necho working plugin")
	if err := os.WriteFile(destPath, original, 0o755); err != nil {
		t.Fatal(err)
	}

	err := writeStreamToFile(&failingReader{data: []byte("partial")}, destPath)
	if err == nil {
		t.Fatal("expected write error, got nil")
	}

	got, readErr := os.ReadFile(destPath)
	if readErr != nil {
		t.Fatalf("reading existing binary: %v", readErr)
	}
	if !bytes.Equal(got, original) {
		t.Errorf("existing binary was modified by a failed write: got %q, want %q", got, original)
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 {
		t.Errorf("expected only the original binary in %s, found %d entries", dir, len(entries))
	}
}

func TestWriteReceiptOverSymlinkDoesNotModifyTarget(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlinks require elevated privileges on Windows")
	}

	pluginDir := t.TempDir()
	targetPath := filepath.Join(t.TempDir(), "receipt.yaml")
	targetContent := []byte("name: other")
	if err := os.WriteFile(targetPath, targetContent, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(targetPath, receiptPath(pluginDir, "validate")); err != nil {
		t.Fatal(err)
	}

	if err := writeReceipt(pluginDir, "validate", &plugintypes.Receipt{Name: "validate", Version: "1.2.3"}); err != nil {
		t.Fatalf("writing receipt: %v", err)
	}

	got, err := os.ReadFile(targetPath)
	if err != nil {
		t.Fatalf("reading symlink target: %v", err)
	}
	if !bytes.Equal(got, targetContent) {
		t.Errorf("receipt was written through the symlink: got %q, want %q", got, targetContent)
	}
	if r := ReadReceipt(pluginDir, "validate"); r == nil || r.Version != "1.2.3" {
		t.Errorf("expected installed receipt with version 1.2.3, got %+v", r)
	}

	info, err := os.Stat(receiptPath(pluginDir, "validate"))
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o644 {
		t.Errorf("receipt mode = %o, want 644", info.Mode().Perm())
	}
}
