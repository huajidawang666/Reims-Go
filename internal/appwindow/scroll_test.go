package appwindow

import "testing"

func TestIndependentWheelRemainders(t *testing.T) {
	var w wheelState
	if w.steps(80, true) != 0 || w.steps(-70, false) != 0 || w.steps(45, true) != 1 ||
		w.steps(-50, false) != -1 || w.steps(115, true) != 1 || w.steps(-20, true) != 0 ||
		w.steps(130, true) != 0 {
		t.Fatal(w)
	}
}
