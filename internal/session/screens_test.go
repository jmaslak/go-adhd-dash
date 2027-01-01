// Copyright (C) 2026-2027 Joelle Maslak
// All Rights Reserved - See License

package session

import "testing"

// TestScreens checks that every mode has a whole entry in screens, and a
// name of its own for the activity viewer.
func TestScreens(t *testing.T) {
	byName := map[string]screenMode{}
	for i, d := range screens {
		mode := screenMode(i)
		if d.name == "" || d.draw == nil || d.key == nil {
			t.Errorf("mode %d (%q) is missing its name, draw or key", mode, d.name)
		}
		if other, ok := byName[d.name]; ok {
			t.Errorf("modes %d and %d are both called %q", other, mode, d.name)
		}
		byName[d.name] = mode
	}
}

// TestCommandsRun checks that every command does something, and that no
// name, alias or PF key is given to two.
func TestCommandsRun(t *testing.T) {
	seen := map[string]string{}
	for _, c := range commands {
		if c.run == nil {
			t.Errorf("command %q has no run", c.name)
		}
		words := append([]string{c.name}, c.aliases...)
		if c.key != "" {
			words = append(words, c.key)
		}
		for _, w := range words {
			if other, ok := seen[w]; ok {
				t.Errorf("%q is both %q and %q", w, other, c.name)
			}
			seen[w] = c.name
		}
	}
}
