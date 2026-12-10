//go:build unit
// +build unit

/*
Copyright 2021 The Flux authors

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
	"errors"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	"github.com/fluxcd/cli-utils/pkg/object"
	kustomizev1 "github.com/fluxcd/kustomize-controller/api/v1"
	"github.com/fluxcd/pkg/apis/meta"

	"github.com/fluxcd/flux2/v2/internal/tree"
	"github.com/fluxcd/flux2/v2/internal/utils"
)

func TestTree(t *testing.T) {
	// The cyclic cases set --timeout, which resetCmdArgs does not restore.
	oldTimeout := rootArgs.timeout
	t.Cleanup(func() { rootArgs.timeout = oldTimeout })

	cases := []struct {
		name       string
		args       string
		objectFile string
		goldenFile string
	}{
		{
			"tree kustomization",
			"tree kustomization flux-system",
			"testdata/tree/kustomizations.yaml",
			"testdata/tree/tree.golden",
		},
		{
			"tree kustomization compact",
			"tree kustomization flux-system --compact",
			"testdata/tree/kustomizations.yaml",
			"testdata/tree/tree-compact.golden",
		},
		{
			"tree kustomization empty",
			"tree kustomization empty",
			"testdata/tree/kustomizations.yaml",
			"testdata/tree/tree-empty.golden",
		},
		{
			"tree kustomization escapes control characters",
			"tree kustomization escape",
			"testdata/tree/kustomizations.yaml",
			"testdata/tree/tree-escape.golden",
		},
		{
			"tree kustomization cyclic inventory",
			"tree kustomization cycle-a --timeout=2s",
			"testdata/tree/cyclic-kustomizations.yaml",
			"testdata/tree/tree-cyclic.golden",
		},
		{
			"tree kustomization cyclic inventory json",
			"tree kustomization cycle-a -o json --timeout=2s",
			"testdata/tree/cyclic-kustomizations.yaml",
			"testdata/tree/tree-cyclic-json.golden",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tmpl := map[string]string{
				"fluxns": allocateNamespace("flux-system"),
			}
			testEnv.CreateObjectFile(tc.objectFile, tmpl, t)
			cmd := cmdTestCase{
				args:   tc.args + " -n=" + tmpl["fluxns"],
				assert: assertGoldenTemplateFile(tc.goldenFile, tmpl),
			}
			cmd.runTestCmd(t)
		})
	}
}

// limitedTreeClient fails lookups past a limit, so that a traversal
// regression ends the test instead of recursing forever.
type limitedTreeClient struct {
	client.Client
	gets  int
	limit int
}

func (c *limitedTreeClient) Get(ctx context.Context, key client.ObjectKey, obj client.Object, opts ...client.GetOption) error {
	c.gets++
	if c.gets > c.limit {
		return errors.New("inventory traversal exceeded lookup limit")
	}
	return c.Client.Get(ctx, key, obj, opts...)
}

func TestTreeKustomizationTraversal(t *testing.T) {
	key := func(namespace, name string) client.ObjectKey {
		return client.ObjectKey{Namespace: namespace, Name: name}
	}
	ks := func(namespace, name string, children ...client.ObjectKey) *kustomizev1.Kustomization {
		k := &kustomizev1.Kustomization{ObjectMeta: metav1.ObjectMeta{Namespace: namespace, Name: name}}
		if children != nil {
			k.Status.Inventory = &kustomizev1.ResourceInventory{}
			for _, child := range children {
				k.Status.Inventory.Entries = append(k.Status.Inventory.Entries, kustomizev1.ResourceRef{
					ID:      child.Namespace + "_" + child.Name + "_kustomize.toolkit.fluxcd.io_Kustomization",
					Version: "v1",
				})
			}
		}
		return k
	}
	a, b, c, d := key("ns", "a"), key("ns", "b"), key("ns", "c"), key("ns", "d")
	remote := ks("ns", "b", a, b)
	remote.Spec.KubeConfig = &meta.KubeConfigReference{SecretRef: &meta.SecretKeyReference{Name: "remote"}}
	withConfigMap := ks("ns", "a", b)
	withConfigMap.Status.Inventory.Entries = append(withConfigMap.Status.Inventory.Entries, kustomizev1.ResourceRef{
		ID: "ns_config__ConfigMap", Version: "v1",
	})

	cases := []struct {
		name         string
		root         *kustomizev1.Kustomization
		objects      []*kustomizev1.Kustomization
		compact      bool
		want         string
		wantNotFound bool
	}{
		{
			name:    "three node cycle",
			root:    ks("ns", "a", b),
			objects: []*kustomizev1.Kustomization{ks("ns", "b", c), ks("ns", "c", a)},
			want:    "Kustomization/ns/a\n└── Kustomization/ns/b\n    └── Kustomization/ns/c\n        └── Kustomization/ns/a\n",
		},
		{
			name:    "cycle below root",
			root:    ks("ns", "a", b),
			objects: []*kustomizev1.Kustomization{ks("ns", "b", c), ks("ns", "c", b)},
			want:    "Kustomization/ns/a\n└── Kustomization/ns/b\n    └── Kustomization/ns/c\n        └── Kustomization/ns/b\n",
		},
		{
			name: "self reference",
			root: ks("ns", "a", a),
			want: "Kustomization/ns/a\n",
		},
		{
			name:    "same name in different namespaces",
			root:    ks("ns", "a", key("other", "a")),
			objects: []*kustomizev1.Kustomization{ks("other", "a", a)},
			want:    "Kustomization/ns/a\n└── Kustomization/other/a\n    └── Kustomization/ns/a\n",
		},
		{
			name:    "shared descendant",
			root:    ks("ns", "a", b, c),
			objects: []*kustomizev1.Kustomization{ks("ns", "b", d), ks("ns", "c", d), ks("ns", "d")},
			want:    "Kustomization/ns/a\n├── Kustomization/ns/b\n│   └── Kustomization/ns/d\n└── Kustomization/ns/c\n    └── Kustomization/ns/d\n",
		},
		{
			name: "nil inventory",
			root: ks("ns", "a"),
			want: "Kustomization/ns/a\n",
		},
		{
			name: "empty inventory",
			root: ks("ns", "a", []client.ObjectKey{}...),
			want: "Kustomization/ns/a\n",
		},
		{
			name:    "remote inventory is not traversed",
			root:    ks("ns", "a", b),
			objects: []*kustomizev1.Kustomization{remote},
			want:    "Kustomization/ns/a\n└── Kustomization/ns/b\n    └── Kustomization/ns/a\n",
		},
		{
			name:    "cycle with other objects",
			root:    withConfigMap,
			objects: []*kustomizev1.Kustomization{ks("ns", "b", a)},
			want:    "Kustomization/ns/a\n├── Kustomization/ns/b\n│   └── Kustomization/ns/a\n└── ConfigMap/ns/config\n",
		},
		{
			name:    "cycle with other objects compact",
			root:    withConfigMap,
			objects: []*kustomizev1.Kustomization{ks("ns", "b", a)},
			compact: true,
			want:    "Kustomization/ns/a\n└── Kustomization/ns/b\n    └── Kustomization/ns/a\n",
		},
		{
			name:         "missing child",
			root:         ks("ns", "a", b),
			wantNotFound: true,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			objects := []client.Object{tc.root}
			for _, obj := range tc.objects {
				objects = append(objects, obj)
			}
			kubeClient := &limitedTreeClient{
				Client: fake.NewClientBuilder().WithScheme(utils.NewScheme()).WithObjects(objects...).Build(),
				limit:  8,
			}
			kTree := tree.New(object.ObjMetadata{
				Namespace: tc.root.Namespace,
				Name:      tc.root.Name,
				GroupKind: schema.GroupKind{Group: kustomizev1.GroupVersion.Group, Kind: kustomizev1.KustomizationKind},
			})

			err := treeKustomization(context.Background(), kTree, tc.root, kubeClient, tc.compact)
			if tc.wantNotFound {
				if !apierrors.IsNotFound(err) || !strings.Contains(err.Error(), "failed to find object") {
					t.Fatalf("expected wrapped not-found error, got %v", err)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if diff := cmp.Diff(tc.want, kTree.Print()); diff != "" {
				t.Errorf("tree mismatch (-want +got):\n%s", diff)
			}
		})
	}
}
