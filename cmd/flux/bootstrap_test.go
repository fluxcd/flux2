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

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
)

func TestBootstrapValidate_signingFlags(t *testing.T) {
	tests := []struct {
		name       string
		gpgRing    string
		gpgPass    string
		sshKey     string
		sshPass    string
		sshPassp   string
		privateKey string
		reuse      bool
		wantErr    string
	}{
		{name: "no signing flags is valid"},
		{name: "GPG only is valid", gpgRing: "./testdata/bootstrap/gpg.pgp"},
		{name: "SSH only is valid", sshKey: "./testdata/bootstrap/ed25519.private"},
		{
			name:       "Reuse-private-key with private-key-file is valid",
			privateKey: "./testdata/bootstrap/ed25519.private",
			reuse:      true,
		},
		{
			name:    "GPG + SSH errors",
			gpgRing: "./testdata/bootstrap/gpg.pgp",
			sshKey:  "./testdata/bootstrap/ed25519.private",
			wantErr: "--gpg-* and --ssh-signing-* are mutually exclusive",
		},
		{
			name:       "GPG + reuse errors",
			gpgRing:    "./testdata/bootstrap/gpg.pgp",
			privateKey: "./testdata/bootstrap/ed25519.private",
			reuse:      true,
			wantErr:    "--gpg-* and --ssh-signing-* are mutually exclusive",
		},
		{
			name:       "SSH key-file + reuse errors",
			sshKey:     "./testdata/bootstrap/ed25519.private",
			privateKey: "./testdata/bootstrap/ed25519.private",
			reuse:      true,
			wantErr:    "--ssh-signing-key-file and --ssh-signing-reuse-private-key are mutually exclusive",
		},
		{
			name:    "Reuse without private-key-file errors",
			reuse:   true,
			wantErr: "--ssh-signing-reuse-private-key requires --private-key-file",
		},
		{
			name:    "SSH password without key errors",
			sshPass: "secret",
			wantErr: "--ssh-signing-password requires --ssh-signing-key-file",
		},
		{
			name:     "SSH passphrase alias alone applies",
			sshKey:   "./testdata/bootstrap/ed25519-encrypted.private",
			sshPassp: "abcde12345",
		},
		{
			name:     "SSH password and passphrase with same value passes",
			sshKey:   "./testdata/bootstrap/ed25519-encrypted.private",
			sshPass:  "abcde12345",
			sshPassp: "abcde12345",
		},
		{
			name:     "SSH password and passphrase with different values errors",
			sshKey:   "./testdata/bootstrap/ed25519-encrypted.private",
			sshPass:  "right",
			sshPassp: "wrong",
			wantErr:  "are aliases; do not pass both",
		},
		{
			name:    "SSH malformed key fails pre-flight",
			sshKey:  "./testdata/bootstrap/malformed.private",
			wantErr: "invalid SSH signing key",
		},
		{
			name:    "SSH encrypted key without password fails pre-flight",
			sshKey:  "./testdata/bootstrap/ed25519-encrypted.private",
			wantErr: "passphrase required",
		},
		// The GPG fixture used here is encrypted (passphrase: "right") so that
		// passing the wrong passphrase exercises the Decrypt error path.
		// An unencrypted key would make Decrypt a no-op regardless of the
		// passphrase supplied.
		{
			name:    "GPG with wrong passphrase fails pre-flight",
			gpgRing: "./testdata/bootstrap/gpg-encrypted.pgp",
			gpgPass: "wrong",
			wantErr: "invalid GPG signing key",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			savedDefaultComponents := bootstrapArgs.defaultComponents
			savedGpgRing := bootstrapArgs.gpgKeyRingPath
			savedGpgPass := bootstrapArgs.gpgPassphrase
			savedSshKey := bootstrapArgs.sshSigningKeyFile
			savedSshPass := bootstrapArgs.sshSigningPassword
			savedSshPassp := bootstrapArgs.sshSigningPassphrase
			savedPrivKey := bootstrapArgs.privateKeyFile
			savedReuse := bootstrapArgs.sshSigningReusePrivateKey
			defer func() {
				bootstrapArgs.defaultComponents = savedDefaultComponents
				bootstrapArgs.gpgKeyRingPath = savedGpgRing
				bootstrapArgs.gpgPassphrase = savedGpgPass
				bootstrapArgs.sshSigningKeyFile = savedSshKey
				bootstrapArgs.sshSigningPassword = savedSshPass
				bootstrapArgs.sshSigningPassphrase = savedSshPassp
				bootstrapArgs.privateKeyFile = savedPrivKey
				bootstrapArgs.sshSigningReusePrivateKey = savedReuse
			}()

			// The e2e TestMain calls resetCmdArgs which clears the
			// cobra-populated default components, so seed them here to
			// satisfy the requiredComponents pre-check in bootstrapValidate.
			bootstrapArgs.defaultComponents = bootstrapArgs.requiredComponents
			bootstrapArgs.gpgKeyRingPath = tt.gpgRing
			bootstrapArgs.gpgPassphrase = tt.gpgPass
			bootstrapArgs.sshSigningKeyFile = tt.sshKey
			bootstrapArgs.sshSigningPassword = tt.sshPass
			bootstrapArgs.sshSigningPassphrase = tt.sshPassp
			bootstrapArgs.privateKeyFile = tt.privateKey
			bootstrapArgs.sshSigningReusePrivateKey = tt.reuse

			err := bootstrapValidate()
			if tt.wantErr == "" {
				if err != nil {
					t.Fatalf("expected no error, got: %v", err)
				}
				return
			}
			if err == nil {
				t.Fatalf("expected error containing %q, got nil", tt.wantErr)
			}
			if !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("expected error containing %q, got: %v", tt.wantErr, err)
			}
		})
	}
}

func TestBootstrapValidate_registryCreds(t *testing.T) {
	tests := []struct {
		name    string
		creds   string
		wantErr string
	}{
		{name: "user and password is valid", creds: "fluxcd:secret"},
		{name: "colon in the password is valid", creds: "fluxcd:pa:ss:word"},
		{
			name:    "missing separator errors",
			creds:   "fluxcd",
			wantErr: "invalid --registry-creds format, expected 'user:password'",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			savedDefaultComponents := bootstrapArgs.defaultComponents
			savedCreds := bootstrapArgs.registryCredential
			savedSecret := bootstrapArgs.imagePullSecret
			defer func() {
				bootstrapArgs.defaultComponents = savedDefaultComponents
				bootstrapArgs.registryCredential = savedCreds
				bootstrapArgs.imagePullSecret = savedSecret
			}()

			// Seed the default components, see TestBootstrapValidate_signingFlags.
			bootstrapArgs.defaultComponents = bootstrapArgs.requiredComponents
			bootstrapArgs.registryCredential = tt.creds
			bootstrapArgs.imagePullSecret = "regcred"

			err := bootstrapValidate()
			if tt.wantErr == "" {
				if err != nil {
					t.Fatalf("expected no error, got: %v", err)
				}
				return
			}
			if err == nil {
				t.Fatalf("expected error containing %q, got nil", tt.wantErr)
			}
			if !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("expected error containing %q, got: %v", tt.wantErr, err)
			}
		})
	}
}

// Providers that generate the SSH transport key in-process (github, gitea)
// must reject --ssh-signing-reuse-private-key with their own, provider-
// specific error before bootstrapValidate runs — otherwise the generic
// "--ssh-signing-reuse-private-key requires --private-key-file" error
// shadows the fact that the flag is fundamentally unsupported there.
func TestBootstrapProviderRejectsReuseBeforeValidate(t *testing.T) {
	tests := []struct {
		name    string
		runE    func() error
		wantErr string
	}{
		{
			name:    "github rejects reuse with provider-specific error",
			runE:    func() error { return bootstrapGitHubCmdRun(nil, nil) },
			wantErr: "not supported by 'bootstrap github'",
		},
		{
			name:    "gitea rejects reuse with provider-specific error",
			runE:    func() error { return bootstrapGiteaCmdRun(nil, nil) },
			wantErr: "not supported by 'bootstrap gitea'",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			savedReuse := bootstrapArgs.sshSigningReusePrivateKey
			savedPrivKey := bootstrapArgs.privateKeyFile
			defer func() {
				bootstrapArgs.sshSigningReusePrivateKey = savedReuse
				bootstrapArgs.privateKeyFile = savedPrivKey
			}()

			// Reuse flag set, no --private-key-file: bootstrapValidate
			// would otherwise return "requires --private-key-file".
			bootstrapArgs.sshSigningReusePrivateKey = true
			bootstrapArgs.privateKeyFile = ""

			err := tt.runE()
			if err == nil {
				t.Fatalf("expected error containing %q, got nil", tt.wantErr)
			}
			if !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("expected error containing %q, got: %v", tt.wantErr, err)
			}
		})
	}
}

func TestMapTeamSlice(t *testing.T) {
	tests := []struct {
		name  string
		teams []string
		want  map[string]string
	}{
		{
			name:  "no teams",
			teams: nil,
			want:  map[string]string{},
		},
		{
			name:  "team without permission gets the default",
			teams: []string{"devs"},
			want:  map[string]string{"devs": "maintain"},
		},
		{
			name:  "team with permission",
			teams: []string{"devs:admin"},
			want:  map[string]string{"devs": "admin"},
		},
		{
			name:  "teams with and without permission",
			teams: []string{"devs:admin", "ops", "qa:read"},
			want:  map[string]string{"devs": "admin", "ops": "maintain", "qa": "read"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := mapTeamSlice(tt.teams, "maintain")
			if diff := cmp.Diff(tt.want, got); diff != "" {
				t.Errorf("unexpected team permissions (-want +got):\n%s", diff)
			}
		})
	}
}

func TestReadCAFile(t *testing.T) {
	dir := t.TempDir()
	empty := filepath.Join(dir, "empty.pem")
	if err := os.WriteFile(empty, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	notPEM := filepath.Join(dir, "invalid.pem")
	if err := os.WriteFile(notPEM, []byte("not a certificate"), 0o600); err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name    string
		path    string
		wantErr string
	}{
		{name: "valid CA file", path: "./testdata/create_secret/tls/test-ca.pem"},
		{name: "missing file", path: filepath.Join(dir, "missing.pem"), wantErr: "unable to read TLS CA file"},
		{name: "empty file", path: empty, wantErr: "no PEM encoded certificates found"},
		{name: "not PEM", path: notPEM, wantErr: "no PEM encoded certificates found"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			caBundle, err := readCAFile(tt.path)
			if tt.wantErr == "" {
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				if len(caBundle) == 0 {
					t.Fatal("expected CA bundle content")
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("expected error containing %q, got %v", tt.wantErr, err)
			}
		})
	}
}
