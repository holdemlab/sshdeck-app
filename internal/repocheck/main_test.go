// Package repocheck_test checks the files of the repository that no compiler
// run checks: the Android scaffold, the build scripts and the manifests.
package repocheck_test

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/holdemlab/sshdeck-app/internal/testenv"
)

func TestMain(m *testing.M) { os.Exit(testenv.Main(m)) }

const root = "../.."

func read(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(root, path))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// String literals are matched too, so that "//" or "/*" inside one ("image/*",
// a URL) does not count as the start of a comment.
var commentOrString = regexp.MustCompile(`"(?:\\.|[^"\\\n])*"|'(?:\\.|[^'\\\n])*'|(?s:/\*.*?\*/)|//[^\n]*`)

// code is a Java, Go or Gradle source without its comments.
func code(s string) string {
	return commentOrString.ReplaceAllStringFunc(s, func(m string) string {
		if strings.HasPrefix(m, "/") {
			return ""
		}
		return m
	})
}

func TestCodeRemovesOnlyComments(t *testing.T) {
	t.Parallel()
	in := "a(); // one\nb(\"image/*\", \"http://x\"); /* two\nlines */ c('\\'', '/'); // \"three\nd();\n"
	want := "a(); \nb(\"image/*\", \"http://x\");  c('\\'', '/'); \nd();\n"
	if got := code(in); got != want {
		t.Errorf("code() = %q, want %q", got, want)
	}
}

func contains(t *testing.T, path, text string, wanted ...string) {
	t.Helper()
	for _, w := range wanted {
		if !strings.Contains(text, w) {
			t.Errorf("%s lacks %q", path, w)
		}
	}
}

func matches(t *testing.T, path, text string, patterns ...string) {
	t.Helper()
	for _, p := range patterns {
		if !regexp.MustCompile(p).MatchString(text) {
			t.Errorf("%s does not match %s", path, p)
		}
	}
}

func walk(t *testing.T, dir string, each func(path string)) {
	t.Helper()
	err := filepath.WalkDir(filepath.Join(root, dir), func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			switch d.Name() {
			case "node_modules", ".gradle", "jniLibs", "build":
				if p != filepath.Join(root, dir) {
					return filepath.SkipDir
				}
			}
			return nil
		}
		rel, _ := filepath.Rel(root, p)
		each(rel)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
