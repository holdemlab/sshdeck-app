package repocheck_test

import (
	"maps"
	"regexp"
	"slices"
	"testing"

	service "github.com/holdemlab/sshdeck-app/internal/app"
)

// The page and the service know the same actions.
func TestHotkeyActionsAgree(t *testing.T) {
	t.Parallel()
	const path = "frontend/src/hotkeys.js"
	list := regexp.MustCompile(`HOTKEY_ACTIONS = \[([^\]]*)\]`).FindStringSubmatch(read(t, path))
	if list == nil {
		t.Fatalf("%s has no HOTKEY_ACTIONS list", path)
	}
	var page []string
	for _, m := range regexp.MustCompile(`'(\w+)'`).FindAllStringSubmatch(list[1], -1) {
		page = append(page, m[1])
	}
	slices.Sort(page)
	if actions := slices.Sorted(maps.Keys(service.DefaultHotkeys())); !slices.Equal(page, actions) {
		t.Errorf("page actions %v, service actions %v", page, actions)
	}
}
