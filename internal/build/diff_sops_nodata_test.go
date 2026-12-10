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

package build

import (
	"encoding/base64"
	"testing"

	"github.com/fluxcd/pkg/ssa"
	. "github.com/onsi/gomega"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

func newTestSecret(data map[string]any) *unstructured.Unstructured {
	obj := map[string]any{
		"apiVersion": "v1",
		"kind":       "Secret",
		"metadata":   map[string]any{"name": "app", "namespace": "default"},
	}
	if data != nil {
		obj["data"] = data
	}
	return &unstructured.Unstructured{Object: obj}
}

func TestDiffSopsSecret_liveSecretWithoutData(t *testing.T) {
	g := NewWithT(t)

	masked := base64.StdEncoding.EncodeToString([]byte(mask))
	obj := newTestSecret(map[string]any{"token": masked})
	live := newTestSecret(nil)
	merged := newTestSecret(map[string]any{"token": masked})
	change := &ssa.ChangeSetEntry{Action: ssa.ConfiguredAction}

	g.Expect(func() { diffSopsSecret(obj, live, merged, change) }).ToNot(Panic())
	g.Expect(change.Action).To(Equal(ssa.ConfiguredAction))
}

func TestDiffSopsSecret_neitherSecretHasData(t *testing.T) {
	g := NewWithT(t)

	masked := base64.StdEncoding.EncodeToString([]byte(mask))
	obj := newTestSecret(map[string]any{"token": masked})
	change := &ssa.ChangeSetEntry{Action: ssa.ConfiguredAction}

	g.Expect(func() {
		diffSopsSecret(obj, newTestSecret(nil), newTestSecret(nil), change)
	}).ToNot(Panic())
	g.Expect(change.Action).To(Equal(ssa.UnchangedAction))
}
