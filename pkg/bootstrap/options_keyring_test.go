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

package bootstrap

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/ProtonMail/go-crypto/openpgp"
	. "github.com/onsi/gomega"
)

// openFDsFor returns how many open file descriptors of this process
// point at path.
func openFDsFor(t *testing.T, path string) int {
	t.Helper()
	real, err := filepath.EvalSymlinks(path)
	if err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir("/proc/self/fd")
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, e := range entries {
		target, err := os.Readlink(filepath.Join("/proc/self/fd", e.Name()))
		if err == nil && target == real {
			n++
		}
	}
	return n
}

func TestLoadEntityListFromPath_closesFile(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("relies on /proc/self/fd")
	}

	t.Run("valid key ring", func(t *testing.T) {
		g := NewWithT(t)

		entity, err := openpgp.NewEntity("Alice", "test", "alice@example.com", nil)
		g.Expect(err).ToNot(HaveOccurred())
		var buf bytes.Buffer
		g.Expect(entity.Serialize(&buf)).To(Succeed())
		path := filepath.Join(t.TempDir(), "keyring.gpg")
		g.Expect(os.WriteFile(path, buf.Bytes(), 0o600)).To(Succeed())

		list, err := LoadEntityListFromPath(path)
		g.Expect(err).ToNot(HaveOccurred())
		g.Expect(list).To(HaveLen(1))
		g.Expect(openFDsFor(t, path)).To(BeZero(), "key ring file was left open")
	})

	t.Run("invalid key ring", func(t *testing.T) {
		g := NewWithT(t)

		path := filepath.Join(t.TempDir(), "not-a-keyring.gpg")
		g.Expect(os.WriteFile(path, []byte("this is not a key ring"), 0o600)).To(Succeed())

		_, err := LoadEntityListFromPath(path)
		g.Expect(err).To(HaveOccurred())
		g.Expect(openFDsFor(t, path)).To(BeZero(), "key ring file was left open")
	})
}
