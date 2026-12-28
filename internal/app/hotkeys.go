package app

import (
	"maps"
	"regexp"
	"slices"
	"strings"
)

// hotkeyActions is every action with its default combination, in the order the
// settings show them. The page has the same list and rules (hotkeys.js).
var hotkeyActions = []struct{ id, combo string }{
	{"copy", "Ctrl+Shift+KeyC"},
	{"paste", "Ctrl+Shift+KeyV"},
	{"fontLarger", "Ctrl+PageUp"},
	{"fontSmaller", "Ctrl+PageDown"},
	{"find", "Ctrl+Shift+KeyF"},
}

// combination is the modifiers in a fixed order and one KeyboardEvent.code.
var combination = regexp.MustCompile(`^(Ctrl\+)?(Alt\+)?(Shift\+)?(Key[A-Z]|Digit[0-9]|F([1-9]|1[0-9]|2[0-4])|` +
	`PageUp|PageDown|Home|End|Insert|Delete|ArrowUp|ArrowDown|ArrowLeft|ArrowRight|Minus|Equal|BracketLeft|` +
	`BracketRight|Backslash|Semicolon|Quote|Comma|Period|Slash|Backquote|NumpadAdd|NumpadSubtract)$`)

// DefaultHotkeys returns a new map of every action and its default combination.
func DefaultHotkeys() map[string]string {
	m := make(map[string]string, len(hotkeyActions))
	for _, a := range hotkeyActions {
		m[a.id] = a.combo
	}
	return m
}

// validHotkeys returns a new map: m, and for each missing action its default,
// or "" (unbound) where m has that combination for another action.
func validHotkeys(m map[string]string) (map[string]string, error) {
	out := DefaultHotkeys()
	for _, id := range slices.Sorted(maps.Keys(m)) {
		if _, ok := out[id]; !ok {
			return nil, invalidField("hotkeys", "unknown action %q", id)
		}
	}
	taken := slices.Collect(maps.Values(m))
	for id, combo := range out {
		if slices.Contains(taken, combo) {
			out[id] = ""
		}
	}
	maps.Copy(out, m)
	used := map[string]string{} // combination → action
	for _, a := range hotkeyActions {
		combo := out[a.id]
		if combo == "" {
			continue
		}
		parts := combination.FindStringSubmatch(combo)
		if parts == nil {
			return nil, invalidField("hotkeys", "%q is not a key combination", combo)
		}
		// a function key may stand alone
		if parts[1] == "" && parts[2] == "" && !strings.HasPrefix(parts[4], "F") {
			return nil, invalidField("hotkeys", "%q needs Ctrl or Alt", combo)
		}
		if other, ok := used[combo]; ok {
			return nil, invalidField("hotkeys", "%q is used for both %s and %s", combo, other, a.id)
		}
		used[combo] = a.id
	}
	return out, nil
}

// readHotkeys is validHotkeys for a file or a backup, which must not cost the
// other settings: an action of another version is dropped, and a map that still
// cannot be used becomes the defaults, with the reason.
func readHotkeys(m map[string]string) (map[string]string, error) {
	known := DefaultHotkeys()
	maps.DeleteFunc(m, func(id, _ string) bool { return known[id] == "" })
	out, err := validHotkeys(m)
	if err != nil {
		return known, err
	}
	return out, nil
}
