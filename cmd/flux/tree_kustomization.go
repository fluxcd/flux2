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
	"bytes"
	"compress/gzip"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"strings"

	"github.com/spf13/cobra"
	corev1 "k8s.io/api/core/v1"
	apiextensionsv1 "k8s.io/apiextensions-apiserver/pkg/apis/apiextensions/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/cli-runtime/pkg/printers"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/apiutil"
	"sigs.k8s.io/yaml"

	"github.com/fluxcd/cli-utils/pkg/object"
	helmv2 "github.com/fluxcd/helm-controller/api/v2"
	kustomizev1 "github.com/fluxcd/kustomize-controller/api/v1"
	"github.com/fluxcd/pkg/apis/meta"
	"github.com/fluxcd/pkg/auth"
	authutils "github.com/fluxcd/pkg/auth/utils"
	runtimeClient "github.com/fluxcd/pkg/runtime/client"
	ssautil "github.com/fluxcd/pkg/ssa/utils"

	"github.com/fluxcd/flux2/v2/internal/tree"
	"github.com/fluxcd/flux2/v2/internal/utils"
)

var treeKsCmd = &cobra.Command{
	Use:     "kustomization [name]",
	Aliases: []string{"ks", "kustomization"},
	Short:   "Print the resource inventory of a Kustomization",
	Long:    withPreviewNote(`The tree command prints the resource list reconciled by a Kustomization.'`),
	Example: `  # Print the resources managed by the root Kustomization
  flux tree kustomization flux-system

  # Print the Flux resources managed by the root Kustomization
  flux tree kustomization flux-system --compact`,
	RunE:              treeKsCmdRun,
	ValidArgsFunction: resourceNamesCompletionFunc(kustomizev1.GroupVersion.WithKind(kustomizev1.KustomizationKind)),
}

type TreeKsFlags struct {
	compact           bool
	output            string
	showManagedFields bool
}

var treeKsArgs TreeKsFlags

func init() {
	treeKsCmd.Flags().BoolVar(&treeKsArgs.compact, "compact", false, "list Flux resources only.")
	treeKsCmd.Flags().StringVarP(&treeKsArgs.output, "output", "o", "",
		"the format in which the tree should be printed. can be 'json', 'yaml' or 'full'")
	treeKsCmd.Flags().BoolVar(&treeKsArgs.showManagedFields, "show-managed-fields", false,
		"include managedFields in full resource output")
	treeCmd.AddCommand(treeKsCmd)
}

func treeKsCmdRun(cmd *cobra.Command, args []string) error {
	if len(args) < 1 {
		return fmt.Errorf("kustomization name is required")
	}
	name := args[0]

	ctx, cancel := context.WithTimeout(context.Background(), rootArgs.timeout)
	defer cancel()

	kubeClient, err := utils.KubeClient(kubeconfigArgs, kubeclientOptions)
	if err != nil {
		return err
	}

	k := &kustomizev1.Kustomization{}
	err = kubeClient.Get(ctx, client.ObjectKey{
		Namespace: *kubeconfigArgs.Namespace,
		Name:      name,
	}, k)
	if err != nil {
		return err
	}

	if treeKsArgs.output == "full" {
		root, err := kustomizationToUnstructured(k)
		if err != nil {
			return err
		}
		if !treeKsArgs.showManagedFields {
			stripManagedFields(root)
		}
		kTree := tree.NewResource(root)
		treeKustomizationFull(ctx, kTree, k, root, kubeClient, treeKsArgs.compact, treeKsArgs.showManagedFields)
		data, err := yaml.Marshal(kTree)
		if err != nil {
			return err
		}
		rootCmd.Println(string(data))
		return nil
	}

	kTree := tree.New(object.ObjMetadata{
		Namespace: k.Namespace,
		Name:      k.Name,
		GroupKind: schema.GroupKind{Group: kustomizev1.GroupVersion.Group, Kind: kustomizev1.KustomizationKind},
	})

	err = treeKustomization(ctx, kTree, k, kubeClient, treeKsArgs.compact)
	if err != nil {
		return err
	}

	switch treeKsArgs.output {
	case "json":
		data, err := json.MarshalIndent(kTree, "", "  ")
		if err != nil {
			return err
		}
		rootCmd.Println(string(data))
	case "yaml":
		data, err := yaml.Marshal(kTree)
		if err != nil {
			return err
		}
		rootCmd.Println(string(data))
	default:
		rootCmd.Println(printers.EscapeTerminal(kTree.Print()))
	}

	return nil
}

// treeKustomization builds the resource tree rooted at item.
func treeKustomization(ctx context.Context, tree tree.ObjMetadataTree, item *kustomizev1.Kustomization, kubeClient client.Client, compact bool) error {
	return treeKustomizationWithPath(ctx, tree, item, kubeClient, compact, make(map[client.ObjectKey]bool))
}

// treeKustomizationWithPath tracks the Kustomizations on the current path from
// the root, so that an inventory entry pointing back to one of them is printed
// as a leaf instead of being traversed again.
func treeKustomizationWithPath(ctx context.Context, tree tree.ObjMetadataTree, item *kustomizev1.Kustomization, kubeClient client.Client, compact bool, path map[client.ObjectKey]bool) error {
	itemKey := client.ObjectKeyFromObject(item)
	path[itemKey] = true
	defer delete(path, itemKey)

	if item.Status.Inventory == nil || len(item.Status.Inventory.Entries) == 0 {
		return nil
	}

	compactGroup := "toolkit.fluxcd.io"

	for _, entry := range item.Status.Inventory.Entries {
		objMetadata, err := object.ParseObjMetadata(entry.ID)
		if err != nil {
			return err
		}

		if compact && !strings.Contains(objMetadata.GroupKind.Group, compactGroup) {
			continue
		}

		isKustomization := objMetadata.GroupKind.Group == kustomizev1.GroupVersion.Group &&
			objMetadata.GroupKind.Kind == kustomizev1.KustomizationKind
		objectKey := client.ObjectKey{Namespace: objMetadata.Namespace, Name: objMetadata.Name}
		if isKustomization && objectKey == itemKey {
			continue
		}

		ks := tree.Add(objMetadata)

		if objMetadata.GroupKind.Group == helmv2.GroupVersion.Group &&
			objMetadata.GroupKind.Kind == helmv2.HelmReleaseKind {
			objects, err := getHelmReleaseInventory(
				ctx, client.ObjectKey{
					Namespace: objMetadata.Namespace,
					Name:      objMetadata.Name,
				}, kubeClient)
			if err != nil {
				return err
			}

			for _, obj := range objects {
				if compact && !strings.Contains(obj.GroupKind.Group, compactGroup) {
					continue
				}
				ks.Add(obj.ObjMetadata)
			}
		}

		if isKustomization &&
			// skip kustomization if it targets a remote cluster
			item.Spec.KubeConfig == nil &&
			// skip kustomization if it is an ancestor (cyclic inventory)
			!path[objectKey] {
			k := &kustomizev1.Kustomization{}
			err = kubeClient.Get(ctx, objectKey, k)
			if err != nil {
				return fmt.Errorf("failed to find object: %w", err)
			}
			err := treeKustomizationWithPath(ctx, ks, k, kubeClient, compact, path)
			if err != nil {
				return err
			}
		}
	}

	return nil
}

func kustomizationToUnstructured(k *kustomizev1.Kustomization) (*unstructured.Unstructured, error) {
	objectMap, err := runtime.DefaultUnstructuredConverter.ToUnstructured(k)
	if err != nil {
		return nil, err
	}
	u := &unstructured.Unstructured{Object: objectMap}
	u.SetGroupVersionKind(kustomizev1.GroupVersion.WithKind(kustomizev1.KustomizationKind))
	return u, nil
}

func treeKustomizationFull(ctx context.Context, kTree tree.ObjMetadataTree, item *kustomizev1.Kustomization,
	itemObj *unstructured.Unstructured, itemClient client.Client, compact, showManagedFields bool) {
	if item.Status.Inventory == nil || len(item.Status.Inventory.Entries) == 0 {
		return
	}

	// The inventory objects live on the cluster targeted by spec.kubeConfig,
	// which may differ from the cluster where the Kustomization object lives.
	targetClient, err := clientForKubeConfig(ctx, itemClient, item.Namespace, item.Spec.KubeConfig,
		kustomizev1.GroupVersion.Group, kustomizev1.KustomizationKind, item)
	if err != nil {
		setObjectError(itemObj, fmt.Errorf("failed to build client for Kustomization %s: %w",
			client.ObjectKeyFromObject(item), err))
		return
	}

	compactGroup := "toolkit.fluxcd.io"

	for _, entry := range item.Status.Inventory.Entries {
		objMetadata, err := object.ParseObjMetadata(entry.ID)
		if err != nil {
			setObjectError(itemObj, fmt.Errorf("failed to parse inventory entry %q: %w", entry.ID, err))
			return
		}

		if compact && !strings.Contains(objMetadata.GroupKind.Group, compactGroup) {
			continue
		}

		if objMetadata.GroupKind.Group == kustomizev1.GroupVersion.Group &&
			objMetadata.GroupKind.Kind == kustomizev1.KustomizationKind &&
			objMetadata.Namespace == item.Namespace &&
			objMetadata.Name == item.Name {
			continue
		}

		gvk := schema.GroupVersionKind{
			Group:   objMetadata.GroupKind.Group,
			Version: entry.Version,
			Kind:    objMetadata.GroupKind.Kind,
		}
		obj := getFullObject(ctx, targetClient, gvk, objMetadata)
		if !showManagedFields {
			stripManagedFields(obj)
		}
		ks := kTree.AddResource(obj)

		if gvk.Group == helmv2.GroupVersion.Group && gvk.Kind == helmv2.HelmReleaseKind {
			hr := &helmv2.HelmRelease{}
			key := client.ObjectKey{Namespace: objMetadata.Namespace, Name: objMetadata.Name}
			if err := targetClient.Get(ctx, key, hr); err != nil {
				setObjectError(obj, fmt.Errorf("failed to get HelmRelease %s: %w", key, err))
				continue
			}

			// The Helm release storage and its resources live on the cluster
			// targeted by the HelmRelease kubeConfig.
			helmClient, err := clientForKubeConfig(ctx, targetClient, hr.Namespace, hr.Spec.KubeConfig,
				helmv2.GroupVersion.Group, helmv2.HelmReleaseKind, hr)
			if err != nil {
				setObjectError(obj, fmt.Errorf("failed to build client for HelmRelease %s: %w", key, err))
				continue
			}

			objects, err := helmReleaseInventory(ctx, hr, helmClient)
			if err != nil {
				setObjectError(obj, fmt.Errorf("failed to get inventory for HelmRelease %s: %w", key, err))
				continue
			}

			for _, manifestObj := range objects {
				if compact && !strings.Contains(manifestObj.GroupKind.Group, compactGroup) {
					continue
				}
				fullObj := getFullObject(ctx, helmClient, schema.GroupVersionKind{
					Group:   manifestObj.GroupKind.Group,
					Version: manifestObj.Version,
					Kind:    manifestObj.GroupKind.Kind,
				}, manifestObj.ObjMetadata)
				if !showManagedFields {
					stripManagedFields(fullObj)
				}
				ks.AddResource(fullObj)
			}
		}

		if gvk.Group == kustomizev1.GroupVersion.Group && gvk.Kind == kustomizev1.KustomizationKind {
			k := &kustomizev1.Kustomization{}
			key := client.ObjectKey{Namespace: objMetadata.Namespace, Name: objMetadata.Name}
			if err := targetClient.Get(ctx, key, k); err != nil {
				setObjectError(obj, fmt.Errorf("failed to get Kustomization %s: %w", key, err))
				continue
			}
			treeKustomizationFull(ctx, ks, k, obj, targetClient, compact, showManagedFields)
		}
	}
}

// clientForKubeConfig returns a client for the cluster targeted by the given
// kubeConfig reference, using baseClient to read the referenced Secret or
// ConfigMap. When kubeConfig is nil, baseClient is returned unchanged.
// This mirrors the remote client construction used by kustomize-controller
// and helm-controller.
func clientForKubeConfig(ctx context.Context, baseClient client.Client, namespace string,
	kubeConfig *meta.KubeConfigReference, group, kind string, obj client.Object) (client.Client, error) {
	if kubeConfig == nil {
		return baseClient, nil
	}

	var provider runtimeClient.ProviderRESTConfigFetcher
	if kubeConfig.SecretRef == nil && kubeConfig.ConfigMapRef != nil {
		provider = runtimeClient.ProviderRESTConfigFetcher(
			authutils.GetRESTConfigFetcher(
				authutils.WithAuthOptions(auth.WithObject(group, kind, obj)),
			),
		)
	}

	impersonator := runtimeClient.NewImpersonator(baseClient,
		runtimeClient.WithScheme(baseClient.Scheme()),
		runtimeClient.WithKubeConfig(kubeConfig, runtimeClient.KubeConfigOptions{}, namespace, provider),
	)
	remoteClient, _, err := impersonator.GetClient(ctx)
	if err != nil {
		return nil, err
	}
	return remoteClient, nil
}

// getFullObject returns the object fetched from kubeClient. When the object
// cannot be retrieved, it returns a metadata stub with the error reflected in
// the object body instead of failing the whole tree.
func getFullObject(ctx context.Context, kubeClient client.Client, gvk schema.GroupVersionKind, objMetadata object.ObjMetadata) *unstructured.Unstructured {
	obj := &unstructured.Unstructured{}
	obj.SetGroupVersionKind(gvk)
	err := kubeClient.Get(ctx, client.ObjectKey{
		Namespace: objMetadata.Namespace,
		Name:      objMetadata.Name,
	}, obj)
	if err == nil {
		redactSecretData(obj, gvk)
		return obj
	}

	obj.Object = nil
	if gvk.Version != "" {
		obj.SetAPIVersion(gvk.GroupVersion().String())
	}
	obj.SetKind(gvk.Kind)
	obj.SetName(objMetadata.Name)
	obj.SetNamespace(objMetadata.Namespace)
	setObjectError(obj, fmt.Errorf("failed to get %s %s/%s: %w",
		gvk.Kind, objMetadata.Namespace, objMetadata.Name, err))
	return obj
}

func setObjectError(obj *unstructured.Unstructured, err error) {
	if obj == nil || err == nil {
		return
	}
	if obj.Object == nil {
		obj.Object = make(map[string]any)
	}
	obj.Object["error"] = err.Error()
}

func redactSecretData(obj *unstructured.Unstructured, gvk schema.GroupVersionKind) {
	if obj == nil || gvk.Group != "" || gvk.Kind != "Secret" {
		return
	}
	for _, field := range []string{"data", "stringData"} {
		values, ok := obj.Object[field].(map[string]any)
		if !ok {
			continue
		}
		for key := range values {
			values[key] = "***"
		}
	}
}

func stripManagedFields(obj *unstructured.Unstructured) {
	if obj == nil {
		return
	}
	obj.Object["metadata"] = stripManagedFieldsFromMap(obj.Object["metadata"])
}

func stripManagedFieldsFromMap(value any) any {
	metadata, ok := value.(map[string]any)
	if !ok {
		return value
	}
	delete(metadata, "managedFields")
	return metadata
}

type hrStorage struct {
	Name     string `json:"name,omitempty"`
	Manifest string `json:"manifest,omitempty"`
}

type inventoryObject struct {
	object.ObjMetadata
	Version string
}

// getHelmReleaseInventory returns the objects managed by a HelmRelease,
// skipping releases that target a remote cluster. It is used for the
// metadata-only tree.
func getHelmReleaseInventory(ctx context.Context, objectKey client.ObjectKey, kubeClient client.Client) ([]inventoryObject, error) {
	hr := &helmv2.HelmRelease{}
	if err := kubeClient.Get(ctx, objectKey, hr); err != nil {
		return nil, err
	}

	// skip release if it targets a remote clusters
	if hr.Spec.KubeConfig != nil {
		return nil, nil
	}

	return helmReleaseInventory(ctx, hr, kubeClient)
}

// helmReleaseInventory returns the objects managed by a HelmRelease. The
// storageClient must target the cluster where the Helm release is stored,
// which is the cluster targeted by hr.Spec.KubeConfig when set.
func helmReleaseInventory(ctx context.Context, hr *helmv2.HelmRelease, storageClient client.Client) ([]inventoryObject, error) {
	objectKey := client.ObjectKeyFromObject(hr)
	storageNamespace := hr.Status.StorageNamespace
	latest := hr.Status.History.Latest()
	if len(storageNamespace) == 0 || latest == nil {
		// Skip release if it has no current
		return nil, nil
	}

	storageKey := client.ObjectKey{
		Namespace: storageNamespace,
		Name:      fmt.Sprintf("sh.helm.release.v1.%s.v%v", latest.Name, latest.Version),
	}

	storageSecret := &corev1.Secret{}
	if err := storageClient.Get(ctx, storageKey, storageSecret); err != nil {
		// skip release if it has no storage
		if apierrors.IsNotFound(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("failed to find the Helm storage object for HelmRelease '%s': %w", objectKey.String(), err)
	}

	releaseData, releaseFound := storageSecret.Data["release"]
	if !releaseFound {
		return nil, fmt.Errorf("failed to decode the Helm storage object for HelmRelease '%s'", objectKey.String())
	}

	// extract objects from Helm storage
	rls, err := decodeHelmReleaseStorage(releaseData)
	if err != nil {
		return nil, fmt.Errorf("failed to decode the Helm storage object for HelmRelease '%s': %w", objectKey.String(), err)
	}

	objects, err := ssautil.ReadObjects(strings.NewReader(rls.Manifest))
	if err != nil {
		return nil, fmt.Errorf("failed to read the Helm storage object for HelmRelease '%s': %w", objectKey.String(), err)
	}

	// set the namespace on namespaced objects
	for _, obj := range objects {
		if obj.GetNamespace() == "" {
			if isNamespaced, _ := apiutil.IsObjectNamespaced(obj, storageClient.Scheme(), storageClient.RESTMapper()); isNamespaced {
				obj.SetNamespace(latest.Namespace)
			}
		}
	}

	result := make([]inventoryObject, 0, len(objects))
	for _, obj := range objects {
		result = append(result, inventoryObject{
			ObjMetadata: object.UnstructuredToObjMetadata(obj),
			Version:     obj.GroupVersionKind().Version,
		})
	}

	// search for CRDs managed by the HelmRelease if installing or upgrading CRDs is enabled in spec
	if (hr.Spec.Install != nil && len(hr.Spec.Install.CRDs) > 0 && hr.Spec.Install.CRDs != helmv2.Skip) ||
		(hr.Spec.Upgrade != nil && len(hr.Spec.Upgrade.CRDs) > 0 && hr.Spec.Upgrade.CRDs != helmv2.Skip) {
		selector := client.MatchingLabels{
			fmt.Sprintf("%s/name", helmv2.GroupVersion.Group):      hr.GetName(),
			fmt.Sprintf("%s/namespace", helmv2.GroupVersion.Group): hr.GetNamespace(),
		}
		crdKind := "CustomResourceDefinition"
		var list apiextensionsv1.CustomResourceDefinitionList
		if err := storageClient.List(ctx, &list, selector); err == nil {
			for _, crd := range list.Items {
				found := false
				for _, r := range result {
					if r.Name == crd.GetName() && r.GroupKind.Kind == crdKind {
						found = true
						break
					}
				}

				if !found {
					result = append(result, inventoryObject{
						Name: crd.GetName(),
						GroupKind: schema.GroupKind{
							Group: apiextensionsv1.GroupName,
							Kind:  crdKind,
						},
						Version: apiextensionsv1.SchemeGroupVersion.Version,
					})
				}
			}
		}
	}

	return result, nil
}

// decodeHelmReleaseStorage decodes the base64 encoded, optionally gzip
// compressed, Helm release storage payload into an hrStorage.
//
// adapted from https://github.com/helm/helm/blob/02685e94bd3862afcb44f6cd7716dbeb69743567/pkg/storage/driver/util.go
func decodeHelmReleaseStorage(releaseData []byte) (*hrStorage, error) {
	b, err := base64.StdEncoding.DecodeString(string(releaseData))
	if err != nil {
		return nil, err
	}

	// For backwards compatibility with releases that were stored before
	// compression was introduced we skip decompression if the gzip magic
	// header is not found. The length check guards against payloads that
	// are shorter than the header.
	magicGzip := []byte{0x1f, 0x8b, 0x08}
	if len(b) > 3 && bytes.Equal(b[0:3], magicGzip) {
		r, err := gzip.NewReader(bytes.NewReader(b))
		if err != nil {
			return nil, err
		}
		defer r.Close()
		b2, err := io.ReadAll(r)
		if err != nil {
			return nil, err
		}
		b = b2
	}

	var rls hrStorage
	if err := json.Unmarshal(b, &rls); err != nil {
		return nil, err
	}
	return &rls, nil
}
