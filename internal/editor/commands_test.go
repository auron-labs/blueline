package editor

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestKeyPressRunsAtMostOneCommand(t *testing.T) {
	for key := ui.Key(0); key < 256; key++ {
		for mods := ui.Modifiers(0); mods < 16; mods++ {
			ev := ui.InputEvent{Key: key, Mods: mods}
			var ids []string
			for _, c := range commands {
				if c.run == nil {
					continue
				}
				for _, sc := range c.keys {
					if sc.matches(ev) {
						ids = append(ids, c.id)
						break
					}
				}
			}
			if len(ids) > 1 {
				t.Errorf("key %d with modifiers %d runs %v", key, mods, ids)
			}
		}
	}
}
