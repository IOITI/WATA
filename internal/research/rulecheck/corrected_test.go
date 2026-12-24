package rulecheck

import "testing"

// What the Python does wrong and the Go does not (docs/go-port/README.md): it kept a warning again for each run that said it,
// ten times the same and none of the others.
func TestAWarningIsKeptOnceHoweverManyRunsSayIt(t *testing.T) {
	tested := &Tested{}
	for range 12 {
		tested.Warn("na in a loop")
	}
	tested.Warn(nil)
	tested.Warn("another")
	if len(tested.Warnings) != 2 || tested.Warnings[0] != "na in a loop" || tested.Warnings[1] != "another" {
		t.Errorf("kept: %q", tested.Warnings)
	}
	for one := range 20 {
		tested.Warn(string(rune('a' + one)))
	}
	if len(tested.Warnings) != mostWarnings {
		t.Errorf("%d are kept", len(tested.Warnings))
	}
}
