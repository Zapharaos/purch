package utils

import "testing"

func TestSafelySurvivesAPanic(t *testing.T) {
	if Safely("broken", func() { panic("test") }) {
		t.Error("a panic is reported as a success")
	}
	if !Safely("working", func() {}) {
		t.Error("a success is reported as a panic")
	}
}
