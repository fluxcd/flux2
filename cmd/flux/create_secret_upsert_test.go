//go:build unit
// +build unit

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
	"context"
	"testing"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/types"
)

// TestUpsertSecretReplacesCredentials runs create secret git twice with a
// different authentication method and checks that the stored keys are the
// generated ones. The Git client reads bearerToken before username and
// password, so a token left behind by the first run keeps being used.
func TestUpsertSecretReplacesCredentials(t *testing.T) {
	tests := []struct {
		name    string
		first   string
		second  string
		want    map[string]string
		dropped []string
	}{
		{
			name:    "bearer token replaced by basic auth",
			first:   "--bearer-token=old-token",
			second:  "--username=my-username --password=my-password",
			want:    map[string]string{"username": "my-username", "password": "my-password"},
			dropped: []string{"bearerToken"},
		},
		{
			name:    "basic auth replaced by bearer token",
			first:   "--username=my-username --password=my-password",
			second:  "--bearer-token=new-token",
			want:    map[string]string{"bearerToken": "new-token"},
			dropped: []string{"username", "password"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ns := allocateNamespace("secret-upsert")
			setupTestNamespace(ns, t)

			for _, flags := range []string{tt.first, tt.second} {
				cmd := cmdTestCase{
					args: "create secret git podinfo-auth" +
						" --url=https://github.com/stefanprodan/podinfo " + flags + " -n=" + ns,
					assert: assertSuccess(),
				}
				cmd.runTestCmd(t)
			}

			var secret corev1.Secret
			key := types.NamespacedName{Namespace: ns, Name: "podinfo-auth"}
			if err := testEnv.client.Get(context.Background(), key, &secret); err != nil {
				t.Fatalf("failed to get secret %s: %v", key, err)
			}

			for k, want := range tt.want {
				if got := string(secret.Data[k]); got != want {
					t.Errorf("secret key %q: got %q, want %q", k, got, want)
				}
			}
			for _, k := range tt.dropped {
				if _, ok := secret.Data[k]; ok {
					t.Errorf("secret key %q from the previous authentication method was not removed", k)
				}
			}
		})
	}
}
