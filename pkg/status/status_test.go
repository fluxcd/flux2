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

package status

import (
	"strings"
	"testing"
	"time"

	appsv1 "k8s.io/api/apps/v1"
	"k8s.io/apimachinery/pkg/api/meta"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	"github.com/fluxcd/cli-utils/pkg/object"

	"github.com/fluxcd/flux2/v2/pkg/log"
)

// TestAssessReportsCollectorError ensures that an error event from the status
// poller is returned as the collector reported it instead of being reported as
// a timeout.
func TestAssessReportsCollectorError(t *testing.T) {
	scheme := runtime.NewScheme()
	if err := appsv1.AddToScheme(scheme); err != nil {
		t.Fatalf("failed to add appsv1 to scheme: %v", err)
	}
	mapper := meta.NewDefaultRESTMapper([]schema.GroupVersion{appsv1.SchemeGroupVersion})
	mapper.Add(appsv1.SchemeGroupVersion.WithKind("Deployment"), meta.RESTScopeNamespace)

	c := fake.NewClientBuilder().WithScheme(scheme).WithRESTMapper(mapper).Build()
	sc, err := NewStatusCheckerWithClient(c, 50*time.Millisecond, 5*time.Second, log.NopLogger{})
	if err != nil {
		t.Fatalf("NewStatusCheckerWithClient failed: %v", err)
	}

	deployment := object.ObjMetadata{
		Name:      "source-controller",
		GroupKind: schema.GroupKind{Group: "apps", Kind: "Deployment"},
	}

	start := time.Now()
	err = sc.Assess(deployment)
	elapsed := time.Since(start)
	if err == nil {
		t.Fatal("expected an error for a namespace-scoped resource without a namespace, got nil")
	}
	if !strings.Contains(err.Error(), "namespace") {
		t.Fatalf("expected the collector error about the missing namespace, got: %q", err.Error())
	}
	if elapsed >= sc.timeout {
		t.Fatalf("expected the collector error to be returned before the timeout (elapsed=%v, timeout=%v)", elapsed, sc.timeout)
	}
}
