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
	"testing"
)

func TestTreeArtifactGenerator(t *testing.T) {
	tmpl := map[string]string{
		"fluxns": allocateNamespace("flux-system"),
	}
	testEnv.CreateObjectFile("testdata/tree/artifact-generators.yaml", tmpl, t)
	cmd := cmdTestCase{
		args:   "tree artifact generator escape -n=" + tmpl["fluxns"],
		assert: assertGoldenTemplateFile("testdata/tree/tree-artifact-generator-escape.golden", tmpl),
	}
	cmd.runTestCmd(t)
}
