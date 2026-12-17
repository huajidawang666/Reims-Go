package app

import (
	"testing"

	"github.com/Nwflower/reims-go/internal/host/ptp"
)

func TestTouchRelayPumpTargets(t *testing.T) {
	got := touchContacts([]ptp.Contact{{ID: 2, X: 0, Y: 1, Tip: true}, {ID: 5, X: 0.5, Y: 0.25}})
	if got[0].X != 0 || got[0].Y != 65535 || !got[0].Tip || got[1].X != 32768 || got[1].Y != 16384 || got[1].Tip {
		t.Fatal(got)
	}
	p := &touchRelayPump{targets: map[string]uint32{"reims:mac": 42}}
	if p.focused(42) != "reims:mac" || p.focused(7) != "" || p.focused(0) != "" {
		t.Fatal("focus must follow the VM's process only")
	}
}
