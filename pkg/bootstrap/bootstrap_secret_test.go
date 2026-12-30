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

package bootstrap

import (
	"context"
	"testing"

	. "github.com/onsi/gomega"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	"github.com/fluxcd/flux2/v2/internal/utils"
	"github.com/fluxcd/flux2/v2/pkg/manifestgen/sourcesecret"
)

func Test_reconcileSecret(t *testing.T) {
	tests := []struct {
		name     string
		existing map[string][]byte
		generate map[string]string
		dropped  []string
	}{
		{
			name:     "bearer token is dropped when basic auth is written",
			existing: map[string][]byte{sourcesecret.BearerTokenKey: []byte("old-token")},
			generate: map[string]string{
				sourcesecret.UsernameSecretKey: "git",
				sourcesecret.PasswordSecretKey: "new-token",
			},
			dropped: []string{sourcesecret.BearerTokenKey},
		},
		{
			name: "basic auth is dropped when a bearer token is written",
			existing: map[string][]byte{
				sourcesecret.UsernameSecretKey: []byte("git"),
				sourcesecret.PasswordSecretKey: []byte("old-token"),
			},
			generate: map[string]string{sourcesecret.BearerTokenKey: "new-token"},
			dropped: []string{
				sourcesecret.UsernameSecretKey,
				sourcesecret.PasswordSecretKey,
			},
		},
		{
			name: "deploy key is dropped when basic auth is written",
			existing: map[string][]byte{
				sourcesecret.PrivateKeySecretKey: []byte("identity"),
				sourcesecret.PublicKeySecretKey:  []byte("identity.pub"),
				sourcesecret.KnownHostsSecretKey: []byte("known_hosts"),
			},
			generate: map[string]string{
				sourcesecret.UsernameSecretKey: "git",
				sourcesecret.PasswordSecretKey: "new-token",
			},
			dropped: []string{
				sourcesecret.PrivateKeySecretKey,
				sourcesecret.PublicKeySecretKey,
				sourcesecret.KnownHostsSecretKey,
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			g := NewWithT(t)

			objKey := client.ObjectKey{Namespace: "flux-system", Name: "flux-system"}
			kubeClient := fake.NewClientBuilder().
				WithScheme(utils.NewScheme()).
				WithObjects(&corev1.Secret{
					ObjectMeta: metav1.ObjectMeta{
						Namespace: objKey.Namespace,
						Name:      objKey.Name,
					},
					Data: tt.existing,
				}).
				Build()

			g.Expect(reconcileSecret(context.Background(), kubeClient, corev1.Secret{
				ObjectMeta: metav1.ObjectMeta{
					Namespace: objKey.Namespace,
					Name:      objKey.Name,
				},
				StringData: tt.generate,
			})).To(Succeed())

			var got corev1.Secret
			g.Expect(kubeClient.Get(context.Background(), objKey, &got)).To(Succeed())

			for _, k := range tt.dropped {
				g.Expect(got.Data).ToNot(HaveKey(k))
			}
			g.Expect(got.StringData).To(Equal(tt.generate))
		})
	}
}
