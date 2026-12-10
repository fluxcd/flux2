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

func newSopsTestSecret(data map[string]any) *unstructured.Unstructured {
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

func TestDiffSopsSecret(t *testing.T) {
	masked := base64.StdEncoding.EncodeToString([]byte(mask))
	value := base64.StdEncoding.EncodeToString([]byte("value"))

	tests := []struct {
		name   string
		live   map[string]any
		merged map[string]any
		want   ssa.Action
	}{
		{
			name:   "same keys",
			live:   map[string]any{"token": value},
			merged: map[string]any{"token": masked},
			want:   ssa.UnchangedAction,
		},
		{
			name:   "different keys",
			live:   map[string]any{"other": value},
			merged: map[string]any{"token": masked},
			want:   ssa.ConfiguredAction,
		},
		{
			name:   "live secret without data",
			live:   nil,
			merged: map[string]any{"token": masked},
			want:   ssa.ConfiguredAction,
		},
		{
			name:   "no data on either side",
			live:   nil,
			merged: nil,
			want:   ssa.UnchangedAction,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			g := NewWithT(t)

			obj := newSopsTestSecret(map[string]any{"token": masked})
			live := newSopsTestSecret(tt.live)
			merged := newSopsTestSecret(tt.merged)
			change := &ssa.ChangeSetEntry{Action: ssa.ConfiguredAction}

			g.Expect(func() { diffSopsSecret(obj, live, merged, change) }).ToNot(Panic())
			g.Expect(change.Action).To(Equal(tt.want))
		})
	}
}
