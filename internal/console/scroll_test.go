package console

import "testing"

func TestScrollCommands(t *testing.T) {
	fine, contacts := scrollCommands([]byte(`[{"name":"magic-trackpad-hid-v1"},{"name":"reims-scroll-v1"}]`))
	if !fine || !contacts {
		t.Fatal("missing command")
	}
	for _, old := range []string{"", "[]", `[{"name":"reims-scroll-v10"}]`} {
		if fine, contacts := scrollCommands([]byte(old)); fine || contacts {
			t.Fatal(old)
		}
	}
}
