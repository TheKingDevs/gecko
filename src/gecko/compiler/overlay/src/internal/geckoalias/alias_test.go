package geckoalias

import "testing"

func TestResolveAlias(t *testing.T) {
	t.Setenv("GECKO_IMPORT_ALIASES", `{"@models":"pgk/models"}`)
	if got := Resolve("main.gk", `"@models"`); got != `"pgk/models"` {
		t.Fatalf("Resolve alias = %s", got)
	}
	if got := Resolve("main.go", `"@models"`); got != `"@models"` {
		t.Fatalf("Resolve non-gecko = %s", got)
	}
}
