package core

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestEventDispatchScriptRejectsNonJSON(t *testing.T) {
	script := EventDispatchScript("tick", json.RawMessage(`1);alert(1)//`))
	if strings.Contains(script, "alert") {
		t.Fatalf("payload was interpolated: %s", script)
	}
	if !strings.Contains(script, `dispatch("tick",null)`) {
		t.Fatalf("script = %s", script)
	}
}
