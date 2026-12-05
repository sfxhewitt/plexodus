package api

import "testing"

func TestFinishedOnce(t *testing.T) {
	var f finishedOnce
	if !f.first(1, 10) {
		t.Fatal("the first report past the end should count")
	}
	for i := 0; i < 5; i++ {
		if f.first(1, 10) {
			t.Fatal("later reports of the same sitting should not count again")
		}
	}
	if !f.first(2, 10) || !f.first(1, 11) {
		t.Fatal("another viewer or another title counts by itself")
	}
}
