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

	. "github.com/onsi/gomega"
	rbacv1 "k8s.io/api/rbac/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	"github.com/fluxcd/flux2/v2/internal/utils"
)

func TestUpsertRoleBinding(t *testing.T) {
	desiredSubjects := []rbacv1.Subject{
		{
			APIGroup: "rbac.authorization.k8s.io",
			Kind:     "User",
			Name:     "gotk:apps:reconciler",
		},
		{
			Kind:      "ServiceAccount",
			Name:      "dev-team",
			Namespace: "apps",
		},
	}
	desiredRoleRef := rbacv1.RoleRef{
		APIGroup: "rbac.authorization.k8s.io",
		Kind:     "ClusterRole",
		Name:     "cluster-admin",
	}

	newRoleBinding := func(subjects []rbacv1.Subject) *rbacv1.RoleBinding {
		return &rbacv1.RoleBinding{
			TypeMeta: metav1.TypeMeta{
				APIVersion: "rbac.authorization.k8s.io/v1",
				Kind:       "RoleBinding",
			},
			ObjectMeta: metav1.ObjectMeta{
				Name:      "dev-team-reconciler",
				Namespace: "apps",
				Labels:    map[string]string{tenantLabel: "dev-team"},
			},
			Subjects: subjects,
			RoleRef:  desiredRoleRef,
		}
	}

	tests := []struct {
		name         string
		existing     []rbacv1.Subject
		wantSubjects []rbacv1.Subject
	}{
		{
			name:         "subject appended out of band is removed",
			existing:     append(append([]rbacv1.Subject{}, desiredSubjects...), rbacv1.Subject{APIGroup: "rbac.authorization.k8s.io", Kind: "User", Name: "attacker"}),
			wantSubjects: desiredSubjects,
		},
		{
			name:         "subject replaced out of band is restored",
			existing:     []rbacv1.Subject{{APIGroup: "rbac.authorization.k8s.io", Kind: "User", Name: "attacker"}},
			wantSubjects: desiredSubjects,
		},
		{
			name:         "matching subjects are left alone",
			existing:     desiredSubjects,
			wantSubjects: desiredSubjects,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			g := NewWithT(t)
			ctx := context.Background()

			kubeClient := fake.NewClientBuilder().
				WithScheme(utils.NewScheme()).
				WithObjects(newRoleBinding(tt.existing)).
				Build()

			desired := newRoleBinding(desiredSubjects)
			g.Expect(upsertRoleBinding(ctx, kubeClient, *desired)).To(Succeed())

			var got rbacv1.RoleBinding
			g.Expect(kubeClient.Get(ctx, types.NamespacedName{
				Namespace: desired.Namespace,
				Name:      desired.Name,
			}, &got)).To(Succeed())

			g.Expect(got.Subjects).To(Equal(tt.wantSubjects))
			g.Expect(got.RoleRef).To(Equal(desiredRoleRef))
		})
	}
}
