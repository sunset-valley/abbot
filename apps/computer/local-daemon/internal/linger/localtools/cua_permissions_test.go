package localtools

import (
	"encoding/json"
	"testing"
)

func TestCuaPermissionAttributionRequiresExplicitEmbedding(t *testing.T) {
	for _, test := range []struct {
		source   string
		embedded bool
		want     bool
	}{
		{`{"attribution":"driver-daemon"}`, false, true},
		{`{"attribution":"host","embedded":true}`, false, false},
		{`{"attribution":"caller"}`, false, false},
		{`{"attribution":"host","embedded":true}`, true, true},
		{`{"attribution":"host","embedded":false}`, true, false},
		{`{"attribution":"driver-daemon"}`, true, false},
		{`{"attribution":"caller"}`, true, false},
	} {
		var permission cuaResult
		if err := json.Unmarshal([]byte(`{"structuredContent":{"accessibility":true,"screen_recording":true,"source":`+test.source+`}}`), &permission); err != nil {
			t.Fatal(err)
		}
		if got := cuaPermissionsGranted(permission, test.embedded); got != test.want {
			t.Fatalf("source=%s embedded=%v got=%v", test.source, test.embedded, got)
		}
		permission.Structured.Accessibility = false
		if cuaPermissionsGranted(permission, test.embedded) {
			t.Fatal("missing OS permission accepted")
		}
		permission.Structured.Accessibility = true
		permission.IsError = true
		if cuaPermissionsGranted(permission, test.embedded) {
			t.Fatal("driver error accepted")
		}
	}
}
