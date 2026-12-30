package status

import (
	"testing"
	"time"

	"k8s.io/apimachinery/pkg/api/meta"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	appsv1 "k8s.io/api/apps/v1"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
)

type nopLogger struct{}

func (nopLogger) Generatef(string, ...interface{}) {}
func (nopLogger) Waitingf(string, ...interface{})  {}
func (nopLogger) Actionf(string, ...interface{})   {}
func (nopLogger) Successf(string, ...interface{})  {}
func (nopLogger) Warningf(string, ...interface{})  {}
func (nopLogger) Failuref(string, ...interface{})  {}

func TestNewStatusCheckerWithClientInvalidPollInterval(t *testing.T) {
	scheme := runtime.NewScheme()
	_ = appsv1.AddToScheme(scheme)
	mapper := meta.NewDefaultRESTMapper([]schema.GroupVersion{appsv1.SchemeGroupVersion})
	mapper.Add(appsv1.SchemeGroupVersion.WithKind("Deployment"), meta.RESTScopeNamespace)
	c := fake.NewClientBuilder().WithScheme(scheme).WithRESTMapper(mapper).Build()

	for _, interval := range []time.Duration{0, -1 * time.Second} {
		sc, err := NewStatusCheckerWithClient(c, interval, 500*time.Millisecond, nopLogger{})
		if err == nil {
			t.Fatalf("expected error for pollInterval=%v, got nil (checker=%v)", interval, sc)
		}
		if sc != nil {
			t.Fatalf("expected nil StatusChecker for pollInterval=%v", interval)
		}
	}
}
