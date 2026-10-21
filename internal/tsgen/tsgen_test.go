package tsgen

import (
	"os"
	"testing"
)

func TestWebTypesAreUpToDate(t *testing.T) {
	want, err := Generate()
	if err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile("../../web/src/api-types.ts")
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != want {
		t.Fatal("web/src/api-types.ts устарел: запустите make types")
	}
}
