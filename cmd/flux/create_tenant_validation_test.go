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
	"fmt"
	"strings"
	"testing"
)

func TestCreateTenantNameValidation(t *testing.T) {
	errorPrefix := func(prefix string) assertFunc {
		return func(output string, err error) error {
			if err == nil {
				return fmt.Errorf("expected error with prefix %q but was success", prefix)
			}
			if !strings.HasPrefix(err.Error(), prefix) {
				return fmt.Errorf("expected error with prefix %q but got %q", prefix, err.Error())
			}
			return nil
		}
	}

	tests := []struct {
		name   string
		args   string
		assert assertFunc
	}{
		{
			name:   "namespace with uppercase and underscore",
			args:   "create tenant dev-team --cluster-role=cluster-admin --with-namespace=Ns_1 --export",
			assert: errorPrefix("invalid namespace 'Ns_1':"),
		},
		{
			name:   "namespace with dot",
			args:   "create tenant dev-team --cluster-role=cluster-admin --with-namespace=a.b --export",
			assert: errorPrefix("invalid namespace 'a.b':"),
		},
		{
			name:   "namespace with slash",
			args:   "create tenant dev-team --cluster-role=cluster-admin --with-namespace=a/b --export",
			assert: errorPrefix("invalid namespace 'a/b':"),
		},
		{
			name:   "service account with underscore",
			args:   "create tenant dev-team --cluster-role=cluster-admin --with-namespace=apps --with-service-account=Bad_SA --export",
			assert: errorPrefix("invalid service-account name 'Bad_SA':"),
		},
		{
			name: "service account with dot",
			args: "create tenant dev-team --cluster-role=cluster-admin --with-namespace=apps --with-service-account=flux.tenant --export",
			assert: func(output string, err error) error {
				if err != nil {
					return err
				}
				if !strings.Contains(output, "name: flux.tenant") {
					return fmt.Errorf("expected service account flux.tenant in output, got:\n%s", output)
				}
				return nil
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cmd := cmdTestCase{
				args:   tt.args,
				assert: tt.assert,
			}
			cmd.runTestCmd(t)
		})
	}
}
