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
	"encoding/json"
	"errors"
	"strings"
	"testing"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"
	"sigs.k8s.io/yaml"

	helmv2 "github.com/fluxcd/helm-controller/api/v2"
	kustomizev1 "github.com/fluxcd/kustomize-controller/api/v1"

	"github.com/fluxcd/cli-utils/pkg/object"
	"github.com/fluxcd/flux2/v2/internal/tree"
)

func TestTree(t *testing.T) {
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

func TestTreeKustomizationFullFlags(t *testing.T) {
	outputFlag := treeKsCmd.Flags().Lookup("output")
	if outputFlag == nil {
		t.Fatal("expected the output flag to be registered")
	}

	managedFieldsFlag := treeKsCmd.Flags().Lookup("show-managed-fields")
	if managedFieldsFlag == nil {
		t.Fatal("expected the show-managed-fields flag to be registered")
	}
	if managedFieldsFlag.DefValue != "false" {
		t.Fatalf("expected show-managed-fields to default to false, got %q", managedFieldsFlag.DefValue)
	}
}

func TestKustomizationToUnstructured(t *testing.T) {
	k := &kustomizev1.Kustomization{}
	k.SetName("podinfo")
	k.SetNamespace("flux-system")

	u, err := kustomizationToUnstructured(k)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if u.GetAPIVersion() != kustomizev1.GroupVersion.String() {
		t.Fatalf("unexpected apiVersion: %q", u.GetAPIVersion())
	}
	if u.GetKind() != kustomizev1.KustomizationKind {
		t.Fatalf("unexpected kind: %q", u.GetKind())
	}
	if u.GetName() != "podinfo" || u.GetNamespace() != "flux-system" {
		t.Fatalf("unexpected object key: %s/%s", u.GetNamespace(), u.GetName())
	}
}

func TestStripManagedFields(t *testing.T) {
	u := &unstructured.Unstructured{Object: map[string]any{
		"apiVersion": "v1",
		"kind":       "ConfigMap",
		"metadata": map[string]any{
			"name": "podinfo",
			"managedFields": []any{
				map[string]any{"manager": "kustomize-controller"},
			},
		},
	}}

	stripManagedFields(u)

	metadata, found, err := unstructured.NestedMap(u.Object, "metadata")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !found {
		t.Fatal("expected metadata")
	}
	if _, found := metadata["managedFields"]; found {
		t.Fatal("expected managedFields to be removed")
	}
}

func TestGetFullObject(t *testing.T) {
	scheme := runtime.NewScheme()
	if err := corev1.AddToScheme(scheme); err != nil {
		t.Fatalf("failed to add core types to scheme: %v", err)
	}

	configMap := &corev1.ConfigMap{}
	configMap.SetName("podinfo")
	configMap.SetNamespace("apps")
	configMap.Data = map[string]string{"key": "value"}

	kubeClient := fake.NewClientBuilder().WithScheme(scheme).WithObjects(configMap).Build()
	gvk := schema.GroupVersionKind{Version: "v1", Kind: "ConfigMap"}
	meta := object.ObjMetadata{Name: "podinfo", Namespace: "apps"}

	obj := getFullObject(t.Context(), kubeClient, gvk, meta)
	if obj.GetName() != "podinfo" || obj.GetNamespace() != "apps" {
		t.Fatalf("unexpected object key: %s/%s", obj.GetNamespace(), obj.GetName())
	}
	if value, found, err := unstructured.NestedString(obj.Object, "data", "key"); err != nil {
		t.Fatalf("unexpected error: %v", err)
	} else if !found || value != "value" {
		t.Fatalf("expected ConfigMap data, got value=%q found=%v", value, found)
	}

	missingMeta := object.ObjMetadata{Name: "missing", Namespace: "apps"}
	fallback := getFullObject(t.Context(), kubeClient, gvk, missingMeta)
	if fallback.GetAPIVersion() != "v1" || fallback.GetKind() != "ConfigMap" {
		t.Fatalf("unexpected fallback GVK: %s %s", fallback.GetAPIVersion(), fallback.GetKind())
	}
	if fallback.GetName() != "missing" {
		t.Fatalf("unexpected fallback name: %q", fallback.GetName())
	}
	if msg, found, err := unstructured.NestedString(fallback.Object, "error"); err != nil {
		t.Fatalf("unexpected error: %v", err)
	} else if !found || msg == "" {
		t.Fatal("expected fallback object to include the missing object error")
	}
}

func TestGetFullObjectReflectsGetErrors(t *testing.T) {
	scheme := runtime.NewScheme()
	if err := corev1.AddToScheme(scheme); err != nil {
		t.Fatalf("failed to add core types to scheme: %v", err)
	}

	kubeClient := fake.NewClientBuilder().
		WithScheme(scheme).
		WithInterceptorFuncs(interceptor.Funcs{
			Get: func(ctx context.Context, c client.WithWatch, key client.ObjectKey, obj client.Object, opts ...client.GetOption) error {
				return apierrors.NewForbidden(schema.GroupResource{Resource: "configmaps"}, key.Name, errors.New("access denied"))
			},
		}).
		Build()

	gvk := schema.GroupVersionKind{Version: "v1", Kind: "ConfigMap"}
	obj := getFullObject(t.Context(), kubeClient, gvk, object.ObjMetadata{Name: "podinfo", Namespace: "apps"})
	if obj.GetAPIVersion() != "v1" || obj.GetKind() != "ConfigMap" || obj.GetName() != "podinfo" {
		t.Fatalf("unexpected stub: %s %s %s", obj.GetAPIVersion(), obj.GetKind(), obj.GetName())
	}
	if msg, found, err := unstructured.NestedString(obj.Object, "error"); err != nil {
		t.Fatalf("unexpected error: %v", err)
	} else if !found || msg == "" {
		t.Fatal("expected the get error to be reflected in the object")
	}
}

func TestHelmReleaseInventory(t *testing.T) {
	scheme := runtime.NewScheme()
	if err := corev1.AddToScheme(scheme); err != nil {
		t.Fatalf("failed to add core types to scheme: %v", err)
	}

	const manifest = "apiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: podinfo\n  namespace: apps\n"
	releaseJSON, err := json.Marshal(hrStorage{Name: "podinfo", Manifest: manifest})
	if err != nil {
		t.Fatalf("failed to marshal release: %v", err)
	}

	secret := &corev1.Secret{}
	secret.SetName("sh.helm.release.v1.podinfo.v1")
	secret.SetNamespace("apps")
	secret.Data = map[string][]byte{"release": []byte(gzipBase64(t, releaseJSON))}

	kubeClient := fake.NewClientBuilder().WithScheme(scheme).WithObjects(secret).Build()

	hr := &helmv2.HelmRelease{}
	hr.SetName("podinfo")
	hr.SetNamespace("apps")
	hr.Status.StorageNamespace = "apps"
	hr.Status.History = helmv2.Snapshots{{
		Name:      "podinfo",
		Namespace: "apps",
		Version:   1,
	}}

	objects, err := helmReleaseInventory(t.Context(), hr, kubeClient)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(objects) != 1 {
		t.Fatalf("expected 1 object, got %d", len(objects))
	}
	if objects[0].Name != "podinfo" || objects[0].Namespace != "apps" || objects[0].Version != "v1" {
		t.Fatalf("unexpected object: %s/%s %s", objects[0].Namespace, objects[0].Name, objects[0].Version)
	}
}

func TestRedactSecretData(t *testing.T) {
	secret := &unstructured.Unstructured{Object: map[string]any{
		"apiVersion": "v1",
		"kind":       "Secret",
		"metadata":   map[string]any{"name": "creds"},
		"data":       map[string]any{"token": "c2VjcmV0"},
		"stringData": map[string]any{"password": "secret"},
	}}

	redactSecretData(secret, schema.GroupVersionKind{Kind: "Secret"})

	for _, field := range []string{"data", "stringData"} {
		values, found, err := unstructured.NestedStringMap(secret.Object, field)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !found || len(values) == 0 {
			t.Fatalf("expected %s to be preserved", field)
		}
		for key, value := range values {
			if value != "***" {
				t.Fatalf("expected %s/%s to be redacted, got %q", field, key, value)
			}
		}
	}
	if secret.GetName() != "creds" {
		t.Fatalf("expected metadata to be preserved, got %q", secret.GetName())
	}

	configMap := &unstructured.Unstructured{Object: map[string]any{
		"apiVersion": "v1",
		"kind":       "ConfigMap",
		"data":       map[string]any{"key": "value"},
	}}
	redactSecretData(configMap, schema.GroupVersionKind{Kind: "ConfigMap"})
	if value, _, _ := unstructured.NestedString(configMap.Object, "data", "key"); value != "value" {
		t.Fatalf("expected non-Secret data to be preserved, got %q", value)
	}
}

func TestFullResourceTreeYAML(t *testing.T) {
	resource := &unstructured.Unstructured{Object: map[string]any{
		"apiVersion": "v1",
		"kind":       "ConfigMap",
		"metadata": map[string]any{
			"name":      "podinfo",
			"namespace": "apps",
		},
	}}
	kTree := tree.NewResource(resource)
	kTree.AddResource(&unstructured.Unstructured{Object: map[string]any{
		"apiVersion": "apps/v1",
		"kind":       "Deployment",
		"metadata": map[string]any{
			"name":      "podinfo",
			"namespace": "apps",
		},
	}})

	data, err := yaml.Marshal(kTree)
	if err != nil {
		t.Fatalf("failed to marshal full resource tree: %v", err)
	}
	output := string(data)
	for _, expected := range []string{
		"resource:",
		"apiVersion: v1",
		"kind: ConfigMap",
		"resources:",
		"apiVersion: apps/v1",
		"kind: Deployment",
	} {
		if !strings.Contains(output, expected) {
			t.Fatalf("expected full resource tree output to contain %q:\n%s", expected, output)
		}
	}
}
