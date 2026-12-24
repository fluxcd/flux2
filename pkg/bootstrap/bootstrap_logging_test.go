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
	"context"
	"fmt"
	"path/filepath"
	"testing"

	"github.com/fluxcd/pkg/git"
	"github.com/fluxcd/pkg/git/repository"
	. "github.com/onsi/gomega"

	"github.com/fluxcd/flux2/v2/pkg/log"
	"github.com/fluxcd/flux2/v2/pkg/manifestgen/install"
	"github.com/fluxcd/flux2/v2/pkg/manifestgen/sourcesecret"
)

// missingDirGitClient reports that no repository has been cloned yet and
// points at a directory that does not exist, so cleaning it fails.
type missingDirGitClient struct {
	repository.Client
	path string
}

func (c *missingDirGitClient) Head() (string, error) { return "", git.ErrNoGitRepository }
func (c *missingDirGitClient) Path() string          { return c.path }

// recordingLogger renders warnings the way the CLI logger does.
type recordingLogger struct {
	log.NopLogger
	warnings []string
}

func (l *recordingLogger) Warningf(format string, a ...any) {
	l.warnings = append(l.warnings, fmt.Sprintf(format, a...))
}

func TestPlainGitBootstrapper_cleanDirWarningIsFormatted(t *testing.T) {
	g := NewWithT(t)

	logger := &recordingLogger{}
	b := &PlainGitBootstrapper{
		gitClient: &missingDirGitClient{path: filepath.Join(t.TempDir(), "missing")},
		logger:    logger,
	}

	err := b.ReconcileComponents(context.Background(), "", install.Options{}, sourcesecret.Options{})
	g.Expect(err).To(HaveOccurred())

	g.Expect(logger.warnings).ToNot(BeEmpty())
	for _, w := range logger.warnings {
		g.Expect(w).ToNot(ContainSubstring("%!"), "warning has a formatting error: %s", w)
		g.Expect(w).To(ContainSubstring("no such file or directory"))
	}
}
