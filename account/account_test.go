package account

import "testing"

func TestLockedIsWhenAllKeysTogetherAreNotEnough(t *testing.T) {
	for name, tt := range map[string]struct {
		state State
		want  bool
	}{
		"no such account":       {State{}, true},
		"no key counts":         {State{Exists: true, Needs: 1}, true},
		"too little weight":     {State{Exists: true, Needs: 3, Keys: map[string]uint32{"a": 1, "b": 1}}, true},
		"one key":               {State{Exists: true, Needs: 1, Keys: map[string]uint32{"a": 1}}, false},
		"two keys needed, both": {State{Exists: true, Needs: 2, Keys: map[string]uint32{"a": 1, "b": 1}}, false},
	} {
		if got := tt.state.Locked(); got != tt.want {
			t.Errorf("%s: locked %v", name, got)
		}
	}
}
