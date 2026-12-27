package repocheck_test

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const fontsDir = "frontend/public/fonts"

// The files of the official releases, unmodified: OFL 1.1 fonts and licences.
var fontFiles = map[string]struct {
	size int
	sum  string
}{
	"FiraCode-Bold.woff2":         {107788, "d778c19803c672d294663e9283c7b752cc125ab266f0ddb8e53b039da92caf67"},
	"FiraCode-OFL.txt":            {4389, "1d41e10031ab125302780a05ec4c91d218e47db0c7e37cf315cce5e608cdc25c"},
	"FiraCode-Regular.woff2":      {103240, "a6ce59520b90e15d7062ffef214f94c8add5a4085c0bbb1683602ef227a4d1fe"},
	"IBMPlexMono-Bold.woff2":      {50380, "ea576f38d05cc44cca48c45314984beb8cc1d2b886f58e1dce99f15dc344eb1d"},
	"IBMPlexMono-OFL.txt":         {4456, "7e6b2818edbd8f6a01ae80641cc8f16a51080d08fb4e532be3a0b6f74adb07da"},
	"IBMPlexMono-Regular.woff2":   {49248, "ba204497f16b6d334cee9d1e963a831b73e3a56e1d6300a8489d18df7214b350"},
	"JetBrainsMono-Bold.woff2":    {94588, "c503cc5ec5f8b2c7666b7ecda1adf44bd45f2e6579b2eba0fc292150416588a2"},
	"JetBrainsMono-OFL.txt":       {4399, "30f0c136e3c88e422d0791acd97238870f9054a9729bc34cf2ff0d4ed8cac4ad"},
	"JetBrainsMono-Regular.woff2": {92164, "a9cb1cd82332b23a47e3a1239d25d13c86d16c4220695e34b243effa999f45f2"},
	"SourceCodePro-Bold.woff2":    {74492, "1916890a0a7e223c45308421dc7f20e31bca062888634ff09a24cb2b4c0b43c6"},
	"SourceCodePro-OFL.txt":       {4566, "7c940e28a5388e9bba866cf0e408edda45fe0899ba98665b8f6ab31dc5e4b8ff"},
	"SourceCodePro-Regular.woff2": {74052, "714eee29b70d191f5bf4b3a06b68f2c50522b1303d31c7d44dcefdcc5f9defd0"},
}

func TestBundledFonts(t *testing.T) {
	t.Parallel()
	entries, err := os.ReadDir(filepath.Join(root, fontsDir))
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	if want := slices.Sorted(maps.Keys(fontFiles)); !slices.Equal(names, want) {
		t.Errorf("%s holds %v, want %v", fontsDir, names, want)
	}
	for name, want := range fontFiles {
		data := read(t, fontsDir+"/"+name)
		sum := sha256.Sum256([]byte(data))
		if len(data) != want.size || hex.EncodeToString(sum[:]) != want.sum {
			t.Errorf("%s is not the original: %d bytes, want %d", name, len(data), want.size)
		}
		if strings.HasSuffix(name, ".woff2") {
			if !strings.HasPrefix(data, "wOF2") {
				t.Errorf("%s is not a woff2 file", name)
			}
		} else {
			contains(t, name, data, "SIL OPEN FONT LICENSE", "Version 1.1")
		}
	}
}

// The android lane of scripts/test.sh runs this on the APK it has built:
// go:embed keeps every file whole inside the native library.
func TestAPKHoldsTheFonts(t *testing.T) {
	t.Parallel()
	apk := os.Getenv("SSHDECK_APK")
	if apk == "" {
		t.Skip("SSHDECK_APK is not set (bash scripts/test.sh android)")
	}
	z, err := zip.OpenReader(apk)
	if err != nil {
		t.Fatal(err)
	}
	defer z.Close()
	f, err := z.Open("lib/arm64-v8a/libwails.so")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	lib, err := io.ReadAll(f)
	if err != nil {
		t.Fatal(err)
	}
	for name := range fontFiles {
		if !bytes.Contains(lib, []byte(read(t, fontsDir+"/"+name))) {
			t.Errorf("%s is not in the APK", name)
		}
	}
}
